// The library (cmd/mobile) in the app's process, for phones and tablets,
// where the system doesn't let an app run its own executable (bridge.c).
#include <napi/native_api.h>
#include <stdlib.h>
#include <string.h>

#include "libactaviva_core.h"

// Messages come from Go's threads. This queue brings them to ArkTS.
static napi_threadsafe_function queue;

typedef struct {
    int32_t kind;
    int64_t id;
    size_t size;
    char data[];
} Message;

static void hear(int32_t kind, int64_t id, const char *data, int64_t size) {
    Message *m = malloc(sizeof(Message) + (size_t)size);
    if (!m) return;
    m->kind = kind;
    m->id = id;
    m->size = (size_t)size;
    memcpy(m->data, data, (size_t)size);
    if (napi_call_threadsafe_function(queue, m, napi_tsfn_nonblocking) != napi_ok) free(m);
}

static void deliver(napi_env env, napi_value callback, void *context, void *data) {
    Message *m = data;
    if (env && callback) {
        napi_handle_scope scope;
        napi_open_handle_scope(env, &scope);
        napi_value self, args[3];
        napi_get_undefined(env, &self);
        napi_create_int32(env, m->kind, &args[0]);
        napi_create_int64(env, m->id, &args[1]);
        if (napi_create_string_utf8(env, m->data, m->size, &args[2]) == napi_ok) {
            napi_call_function(env, self, callback, 3, args, NULL);
        }
        napi_close_handle_scope(env, scope);
    }
    free(m);
}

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

// Opening may migrate the library and closing waits for what runs: both off
// the ArkTS thread.
typedef struct {
    napi_async_work work;
    napi_deferred promise;
    char *options, *error;
} Job;

static void work(napi_env env, void *data) {
    Job *j = data;
    if (j->options) j->error = ActaVivaOpen(j->options, hear);
    else ActaVivaClose();
}

static void settle(napi_env env, napi_status status, void *data) {
    Job *j = data;
    napi_value v;
    // Promise continuations can reopen immediately on this same thread.
    // Go's last message is sent before ActaVivaClose returns.
    if ((!j->options || j->error) && queue) {
        napi_release_threadsafe_function(queue, napi_tsfn_release);
        queue = NULL;
    }
    if (status == napi_ok && !j->error) {
        napi_get_undefined(env, &v);
        napi_resolve_deferred(env, j->promise, v);
    } else {
        napi_value text;
        napi_create_string_utf8(env, j->error ? j->error : "Operation cancelled", NAPI_AUTO_LENGTH, &text);
        napi_create_error(env, NULL, text, &v);
        napi_reject_deferred(env, j->promise, v);
    }
    if (j->error) ActaVivaFree(j->error);
    napi_delete_async_work(env, j->work);
    free(j->options);
    free(j);
}

static napi_value start(napi_env env, char *options) {
    napi_value name, promise;
    Job *j = calloc(1, sizeof(Job));
    if (!j) { free(options); return NULL; }
    j->options = options;
    napi_create_string_utf8(env, "ActaViva", NAPI_AUTO_LENGTH, &name);
    napi_create_promise(env, &j->promise, &promise);
    napi_create_async_work(env, NULL, name, work, settle, j, &j->work);
    napi_queue_async_work(env, j->work);
    return promise;
}

static napi_value open_library(napi_env env, napi_callback_info info) {
    size_t n = 2;
    napi_value args[2], name;
    char *options;
    if (napi_get_cb_info(env, info, &n, args, NULL, NULL) != napi_ok || n != 2 || queue || !(options = utf8(env, args[0]))) {
        napi_throw_error(env, NULL, "The library is already open");
        return NULL;
    }
    napi_create_string_utf8(env, "ActaViva", NAPI_AUTO_LENGTH, &name);
    if (napi_create_threadsafe_function(env, args[1], NULL, name, 0, 1, NULL, NULL, NULL, deliver, &queue) != napi_ok) {
        free(options);
        napi_throw_type_error(env, NULL, "Expected options and a listener");
        return NULL;
    }
    return start(env, options);
}

static napi_value close_library(napi_env env, napi_callback_info info) { return start(env, NULL); }

static bool arguments(napi_env env, napi_callback_info info, size_t want, napi_value *args, int64_t *id) {
    size_t n = want;
    if (napi_get_cb_info(env, info, &n, args, NULL, NULL) == napi_ok && n == want && napi_get_value_int64(env, args[0], id) == napi_ok) return true;
    napi_throw_type_error(env, NULL, "Expected an id first");
    return false;
}

static napi_value call(napi_env env, napi_callback_info info) {
    napi_value args[3];
    int64_t id;
    if (!arguments(env, info, 3, args, &id)) return NULL;
    char *method = utf8(env, args[1]), *body = utf8(env, args[2]);
    if (method && body) ActaVivaCall(id, method, body);
    else napi_throw_type_error(env, NULL, "Expected a method and JSON");
    free(method);
    free(body);
    return NULL;
}

static napi_value cancel(napi_env env, napi_callback_info info) {
    napi_value args[1];
    int64_t id;
    if (arguments(env, info, 1, args, &id)) ActaVivaCancel(id);
    return NULL;
}

static napi_value answer(napi_env env, napi_callback_info info) {
    napi_value args[2];
    int64_t id;
    if (!arguments(env, info, 2, args, &id)) return NULL;
    char *body = utf8(env, args[1]);
    if (body) ActaVivaAnswer(id, body);
    free(body);
    return NULL;
}

static napi_value advance(napi_env env, napi_callback_info info) {
    napi_value args[2];
    int64_t id;
    double done;
    if (arguments(env, info, 2, args, &id) && napi_get_value_double(env, args[1], &done) == napi_ok) ActaVivaAdvance(id, done);
    return NULL;
}

static napi_value init(napi_env env, napi_value exports) {
    napi_property_descriptor methods[] = {
        {"open", NULL, open_library, NULL, NULL, NULL, napi_default, NULL},
        {"close", NULL, close_library, NULL, NULL, NULL, napi_default, NULL},
        {"call", NULL, call, NULL, NULL, NULL, napi_default, NULL},
        {"cancel", NULL, cancel, NULL, NULL, NULL, napi_default, NULL},
        {"answer", NULL, answer, NULL, NULL, NULL, napi_default, NULL},
        {"advance", NULL, advance, NULL, NULL, NULL, napi_default, NULL},
    };
    napi_define_properties(env, exports, sizeof methods / sizeof *methods, methods);
    return exports;
}
static napi_module module = {.nm_version = 1, .nm_register_func = init, .nm_modname = "actaviva_session"};
__attribute__((constructor)) static void register_module(void) { napi_module_register(&module); }
