// The library (cmd/mobile) for Library.kt. Text crosses as UTF-8 bytes: JNI's
// own strings are a UTF-8 of Java's that garbles emoji.
#include <jni.h>
#include <pthread.h>
#include <stdlib.h>

#include "libactaviva_core.h"

static JavaVM *vm;
static jclass library;
static jmethodID heard;
static pthread_key_t attached;

static void detach(void *env) { (*vm)->DetachCurrentThread(vm); }

// Messages come from Go's threads, which Java doesn't know yet. A thread stays
// attached until it ends.
static JNIEnv *environment(void) {
    JNIEnv *env = NULL;
    if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) == JNI_EDETACHED &&
        (*vm)->AttachCurrentThreadAsDaemon(vm, &env, NULL) == JNI_OK) {
        pthread_setspecific(attached, env);
    }
    return env;
}

static void hear(int32_t kind, int64_t id, const char *data, int64_t size) {
    JNIEnv *env = environment();
    if (!env) return;
    jbyteArray bytes = (*env)->NewByteArray(env, (jsize)size);
    if (bytes) {
        (*env)->SetByteArrayRegion(env, bytes, 0, (jsize)size, (const jbyte *)data);
        (*env)->CallStaticVoidMethod(env, library, heard, (jint)kind, (jlong)id, bytes);
        (*env)->DeleteLocalRef(env, bytes);
    }
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionDescribe(env);
        (*env)->ExceptionClear(env);
    }
}

static char *text(JNIEnv *env, jbyteArray v) {
    jsize n = (*env)->GetArrayLength(env, v);
    char *p = malloc((size_t)n + 1);
    if (!p) return NULL;
    (*env)->GetByteArrayRegion(env, v, 0, n, (jbyte *)p);
    p[n] = 0;
    return p;
}

JNIEXPORT jint JNI_OnLoad(JavaVM *java, void *reserved) {
    JNIEnv *env;
    vm = java;
    if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK || pthread_key_create(&attached, detach)) return JNI_ERR;
    jclass c = (*env)->FindClass(env, "moe/kiwi/actaviva/core/Library");
    if (!c) return JNI_ERR;
    library = (*env)->NewGlobalRef(env, c);
    heard = (*env)->GetStaticMethodID(env, library, "hear", "(IJ[B)V");
    return heard ? JNI_VERSION_1_6 : JNI_ERR;
}

JNIEXPORT jbyteArray JNICALL Java_moe_kiwi_actaviva_core_Library_nativeOpen(JNIEnv *env, jclass c, jbyteArray options) {
    char *o = text(env, options);
    if (!o) return NULL;
    char *error = ActaVivaOpen(o, hear);
    free(o);
    if (!error) return NULL;
    jsize n = 0;
    while (error[n]) n++;
    jbyteArray out = (*env)->NewByteArray(env, n);
    if (out) (*env)->SetByteArrayRegion(env, out, 0, n, (const jbyte *)error);
    ActaVivaFree(error);
    return out;
}
JNIEXPORT void JNICALL Java_moe_kiwi_actaviva_core_Library_nativeClose(JNIEnv *env, jclass c) { ActaVivaClose(); }
JNIEXPORT void JNICALL Java_moe_kiwi_actaviva_core_Library_nativeCall(JNIEnv *env, jclass c, jlong id, jbyteArray method, jbyteArray args) {
    char *m = text(env, method), *a = text(env, args);
    if (m && a) ActaVivaCall(id, m, a);
    free(m);
    free(a);
}
JNIEXPORT void JNICALL Java_moe_kiwi_actaviva_core_Library_nativeCancel(JNIEnv *env, jclass c, jlong id) { ActaVivaCancel(id); }
JNIEXPORT void JNICALL Java_moe_kiwi_actaviva_core_Library_nativeAnswer(JNIEnv *env, jclass c, jlong id, jbyteArray data) {
    char *d = text(env, data);
    if (d) ActaVivaAnswer(id, d);
    free(d);
}
JNIEXPORT void JNICALL Java_moe_kiwi_actaviva_core_Library_nativeAdvance(JNIEnv *env, jclass c, jlong id, jdouble done) { ActaVivaAdvance(id, done); }
