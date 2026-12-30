#define _GNU_SOURCE

#include <napi/native_api.h>
#include <pthread.h>
#include <signal.h>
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

// Long-running cancellable requests (pack downloads, full TinyASR transcription,
// live TinyPreview) stream newline-delimited JSON on a dedicated thread.
typedef struct StreamJob {
    int64_t id;
    pid_t pid;
    bool cancelled;
    char *method, *args;
    napi_threadsafe_function tsfn;
    struct StreamJob *next;
} StreamJob;

typedef struct {
    int32_t kind;
    size_t size;
    char data[];
} StreamMsg;

static pthread_mutex_t stream_lock = PTHREAD_MUTEX_INITIALIZER;
static StreamJob *streams = NULL;
static int64_t next_stream_id = 0;

static void deliver_stream(napi_env env, napi_value callback, void *context, void *data) {
    StreamMsg *m = data;
    if (env && callback) {
        napi_handle_scope scope;
        napi_open_handle_scope(env, &scope);
        napi_value self, args[2];
        napi_get_undefined(env, &self);
        napi_create_int32(env, m->kind, &args[0]);
        if (napi_create_string_utf8(env, m->data, m->size, &args[1]) == napi_ok) {
            napi_call_function(env, self, callback, 2, args, NULL);
        }
        napi_close_handle_scope(env, scope);
    }
    free(m);
}

static void emit_stream(napi_threadsafe_function tsfn, int32_t kind, const char *data, size_t size) {
    StreamMsg *m = malloc(sizeof(StreamMsg) + size);
    if (!m) return;
    m->kind = kind;
    m->size = size;
    memcpy(m->data, data, size);
    if (napi_call_threadsafe_function(tsfn, m, napi_tsfn_blocking) != napi_ok) free(m);
}

static void *stream_worker(void *data) {
    StreamJob *j = data;
    int pair[2] = {-1, -1};
    bool got_final = false;
    int st = 0;
    pid_t child = -1;
    if (socketpair(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0, pair) == 0) {
        const char *exe = "/data/storage/el1/bundle/libs/arm64/library.bin";
        char *const argv[] = {"library.bin", j->method, "stream", NULL};
        child = fork();
        if (child == 0) {
            if (dup2(pair[1], STDIN_FILENO) < 0 || dup2(pair[1], STDOUT_FILENO) < 0) _exit(126);
            execv(exe, argv);
            _exit(127);
        }
        close(pair[1]);
        if (child > 0) {
            pthread_mutex_lock(&stream_lock);
            j->pid = child;
            bool kill_now = j->cancelled;
            pthread_mutex_unlock(&stream_lock);
            if (kill_now) kill(child, SIGTERM);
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
                char *start = buf;
                char *nl;
                while ((nl = memchr(start, '\n', (size_t)(buf + used - start))) != NULL) {
                    size_t len = (size_t)(nl - start);
                    if (len > 0 && start[len - 1] == '\r') len--;
                    if (len > 0) {
                        int32_t kind = 1;
                        if (len >= 12 && !memcmp(start, "{\"progress\":", 12)) kind = 2;
                        else if (len >= 9 && !memcmp(start, "{\"turns\":", 9)) kind = 3;
                        else got_final = true;
                        emit_stream(j->tsfn, kind, start, len);
                    }
                    start = nl + 1;
                }
                if (start > buf) {
                    size_t rem = (size_t)(buf + used - start);
                    memmove(buf, start, rem);
                    used = rem;
                }
            }
            free(buf);
            close(pair[0]);
            while (waitpid(child, &st, 0) < 0 && errno == EINTR) {}
        } else {
            close(pair[0]);
        }
    }
    pthread_mutex_lock(&stream_lock);
    StreamJob **pp = &streams;
    while (*pp) {
        if (*pp == j) { *pp = j->next; break; }
        pp = &(*pp)->next;
    }
    bool cancelled = j->cancelled;
    pthread_mutex_unlock(&stream_lock);
    if (!got_final) {
        if (cancelled) {
            const char *msg = "{\"error\":\"Operation cancelled\"}";
            emit_stream(j->tsfn, 1, msg, strlen(msg));
        } else {
            char msg[100];
            int code = child > 0 ? (WIFEXITED(st) ? WEXITSTATUS(st) : 128 + WTERMSIG(st)) : -1;
            int n = snprintf(msg, sizeof(msg), "{\"error\":\"Library unavailable (%d)\"}", code);
            if (n > 0) emit_stream(j->tsfn, 1, msg, (size_t)n);
        }
    }
    napi_release_threadsafe_function(j->tsfn, napi_tsfn_release);
    free(j->method);
    free(j->args);
    free(j);
    return NULL;
}

static napi_value start_stream(napi_env env, napi_callback_info info) {
    size_t n = 3;
    napi_value args[3], name, out;
    if (napi_get_cb_info(env, info, &n, args, NULL, NULL) != napi_ok || n != 3) {
        napi_throw_type_error(env, NULL, "Expected method, JSON and listener");
        return NULL;
    }
    StreamJob *j = calloc(1, sizeof(StreamJob));
    if (!j || !(j->method = utf8(env, args[0])) || !(j->args = utf8(env, args[1]))) {
        if (j) { free(j->method); free(j->args); free(j); }
        napi_throw_type_error(env, NULL, "Expected method, JSON and listener");
        return NULL;
    }
    napi_create_string_utf8(env, "ActaVivaStream", NAPI_AUTO_LENGTH, &name);
    if (napi_create_threadsafe_function(env, args[2], NULL, name, 0, 1, NULL, NULL, NULL, deliver_stream, &j->tsfn) != napi_ok) {
        free(j->method); free(j->args); free(j);
        napi_throw_type_error(env, NULL, "Expected a listener function");
        return NULL;
    }
    pthread_mutex_lock(&stream_lock);
    j->id = ++next_stream_id;
    j->next = streams;
    streams = j;
    int64_t id = j->id;
    pthread_mutex_unlock(&stream_lock);
    pthread_t th;
    pthread_attr_t attr;
    pthread_attr_init(&attr);
    pthread_attr_setdetachstate(&attr, PTHREAD_CREATE_DETACHED);
    if (pthread_create(&th, &attr, stream_worker, j) != 0) {
        pthread_attr_destroy(&attr);
        pthread_mutex_lock(&stream_lock);
        StreamJob **pp = &streams;
        while (*pp) {
            if (*pp == j) { *pp = j->next; break; }
            pp = &(*pp)->next;
        }
        pthread_mutex_unlock(&stream_lock);
        napi_release_threadsafe_function(j->tsfn, napi_tsfn_release);
        free(j->method); free(j->args); free(j);
        napi_create_int64(env, 0, &out);
        return out;
    }
    pthread_attr_destroy(&attr);
    napi_create_int64(env, id, &out);
    return out;
}

static napi_value cancel_stream(napi_env env, napi_callback_info info) {
    size_t n = 1;
    napi_value args[1];
    int64_t id = 0;
    if (napi_get_cb_info(env, info, &n, args, NULL, NULL) != napi_ok || n != 1 ||
        napi_get_value_int64(env, args[0], &id) != napi_ok) {
        return NULL;
    }
    pthread_mutex_lock(&stream_lock);
    for (StreamJob *j = streams; j; j = j->next) {
        if (j->id == id) {
            j->cancelled = true;
            if (j->pid > 0) kill(j->pid, SIGTERM);
            break;
        }
    }
    pthread_mutex_unlock(&stream_lock);
    return NULL;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {
        {"invoke", NULL, invoke, NULL, NULL, NULL, napi_default, NULL},
        {"start", NULL, start_stream, NULL, NULL, NULL, napi_default, NULL},
        {"cancel", NULL, cancel_stream, NULL, NULL, NULL, napi_default, NULL},
    };
    napi_define_properties(env, exports, sizeof methods / sizeof *methods, methods);
    return exports;
}
static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "actaviva"};
__attribute__((constructor)) static void register_module(void) { napi_module_register(&module); }
