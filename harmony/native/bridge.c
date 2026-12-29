#define _GNU_SOURCE

#include <napi/native_api.h>
#include <stdlib.h>
#include <stdbool.h>
#include <string.h>
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <unistd.h>

// Run Go and SQLite off the ArkUI thread. Only the completion callback
// touches JS values, and every call owns its result until the promise settles.
typedef struct {
    napi_async_work work;
    napi_deferred promise;
    char *method, *args, *reply;
    int output;
} Job;

static char *utf8(napi_env env, napi_value v) {
    size_t n = 0;
    if (napi_get_value_string_utf8(env, v, NULL, 0, &n) != napi_ok) return NULL;
    char *p = malloc(n + 1);
    if (p && napi_get_value_string_utf8(env, v, p, n + 1, &n) != napi_ok) {
        free(p);
        return NULL;
    }
    return p;
}
extern bool decodeAudio(int src, int dest);
static void execute(napi_env env, void *data) {
    Job *j = data;
    if (!strcmp(j->method, "decode")) {
        int src, dest;
        bool ok = sscanf(j->args, "%d:%d", &src, &dest) == 2 && decodeAudio(src, dest);
        j->reply = strdup(ok ? "true" : "false");
        return;
    }
    // A fixed, signed executable. The arguments and results use a private
    // socket pair so even large documents and API keys stay off the command line.
    int pair[2];
    if (socketpair(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0, pair)) return;
    const char *exe = "/data/storage/el1/bundle/libs/arm64/library.bin";
    char *const argv[] = {"library.bin", j->method, NULL};
    pid_t child = fork();
    if (child == 0) {
        if (dup2(pair[1], STDIN_FILENO) < 0 || dup2(pair[1], STDOUT_FILENO) < 0) _exit(126);
        // The picker owns the destination. Pass its open handle, never a
        // caller-controlled path. Only this export child inherits the copy.
        if (j->output >= 0 && dup2(j->output, 3) < 0) _exit(126);
        execv(exe, argv);
        _exit(127);
    }
    close(pair[1]);
    if (child < 0) { close(pair[0]); return; }
    size_t left = strlen(j->args);
    char *pos = j->args;
    while (left) {
        ssize_t n = send(pair[0], pos, left, MSG_NOSIGNAL);
        if (n == -1 && errno == EINTR) continue;
        if (n <= 0) break;
        left -= n; pos += n;
    }
    shutdown(pair[0], SHUT_WR);
    size_t used = 0, cap = 8192;
    char *buf = malloc(cap);
    while (buf) {
        if (used == cap - 1) {
            if (cap >= 64 * 1024 * 1024) break;
            char *larger = realloc(buf, cap *= 2);
            if (!larger) break;
            buf = larger;
        }
        ssize_t n = read(pair[0], buf + used, cap - used - 1);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) break;
        used += n;
    }
    close(pair[0]);
    int st = 0;
    while (waitpid(child, &st, 0) < 0 && errno == EINTR) {}
    if (buf && used && !left && WIFEXITED(st) && !WEXITSTATUS(st)) {
        buf[used] = 0;
        j->reply = buf;
    } else {
        free(buf);
        j->reply = malloc(100);
        if (j->reply) snprintf(j->reply, 100, "{\"error\":\"Library unavailable (%d)\"}",
            WIFEXITED(st) ? WEXITSTATUS(st) : 128 + WTERMSIG(st));
    }
}
static void finish(napi_env env, napi_status status, void *data) {
    Job *j = data;
    napi_value result;
    if (status == napi_ok && j->reply && napi_create_string_utf8(env, j->reply, NAPI_AUTO_LENGTH, &result) == napi_ok) {
        napi_resolve_deferred(env, j->promise, result);
    } else {
        napi_create_string_utf8(env, "Operation cancelled", NAPI_AUTO_LENGTH, &result);
        napi_reject_deferred(env, j->promise, result);
    }
    if (j->work) napi_delete_async_work(env, j->work);
    if (j->output >= 0) close(j->output);
    free(j->reply); free(j->args); free(j->method); free(j);
}
static napi_value invoke(napi_env env, napi_callback_info info) {
    size_t n = 3;
    napi_value args[3], promise;
    Job *j = calloc(1, sizeof(Job));
    if (!j || napi_get_cb_info(env, info, &n, args, NULL, NULL) != napi_ok || n < 2 ||
        !(j->method = utf8(env, args[0])) || !(j->args = utf8(env, args[1])) ||
        napi_create_promise(env, &j->promise, &promise) != napi_ok) {
        if (j) { free(j->method); free(j->args); free(j); }
        napi_throw_type_error(env, NULL, "Expected a method and JSON");
        return NULL;
    }
    j->output = -1;
    if (!strcmp(j->method, "exportLibrary")) {
        int32_t fd;
        if (n != 3 || napi_get_value_int32(env, args[2], &fd) != napi_ok || fd < 3 ||
            (j->output = fcntl(fd, F_DUPFD_CLOEXEC, 4)) < 0) {
            finish(env, napi_cancelled, j);
            return promise;
        }
    }
    if (napi_create_async_work(env, NULL, args[0], execute, finish, j, &j->work) != napi_ok ||
        napi_queue_async_work(env, j->work) != napi_ok) finish(env, napi_cancelled, j);
    return promise;
}
static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {{"invoke", NULL, invoke, NULL, NULL, NULL, napi_default, NULL}};
    napi_define_properties(env, exports, 1, methods);
    return exports;
}
static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "actaviva"};
__attribute__((constructor)) static void register_module(void) { napi_module_register(&module); }
