//go:build linux && ohos && cgo

package tinyasr

/*
#cgo LDFLAGS: -ldl

#include <dlfcn.h>
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>

typedef uint32_t (*fn_tinyasr_version)(void);
typedef void *(*fn_tinyasr_load)(const uint8_t *, size_t, const uint8_t *, size_t, char *, size_t);
typedef void (*fn_tinyasr_set_threads)(void *, uint32_t);
typedef void (*fn_tinyasr_free)(void *);
typedef void *(*fn_tinyasr_file_new)(const void *, const char *, uint32_t, char *, size_t);
typedef void (*fn_tinyasr_file_push)(void *, const float *, size_t);
typedef void (*fn_tinyasr_file_finish)(void *);
typedef const char *(*fn_tinyasr_file_next)(void *);
typedef void (*fn_tinyasr_file_free)(void *);
typedef void *(*fn_tinylid_load)(const uint8_t *, size_t);
typedef void (*fn_tinylid_set_threads)(void *, uint32_t);
typedef int32_t (*fn_tinylid_set_vad)(void *, const uint8_t *, size_t);
typedef int32_t (*fn_tinylid_detect)(const void *, const float *, size_t, const char *, char *, size_t, float *);
typedef void (*fn_tinylid_free)(void *);
typedef int32_t (*fn_actaviva_vad)(const uint8_t *, size_t, const float *, size_t, float *, size_t);

static struct {
	void *handle;
	fn_tinyasr_version version;
	fn_tinyasr_load load;
	fn_tinyasr_set_threads set_threads;
	fn_tinyasr_free free_models;
	fn_tinyasr_file_new file_new;
	fn_tinyasr_file_push file_push;
	fn_tinyasr_file_finish file_finish;
	fn_tinyasr_file_next file_next;
	fn_tinyasr_file_free file_free;
	fn_tinylid_load lid_load;
	fn_tinylid_set_threads lid_set_threads;
	fn_tinylid_set_vad lid_set_vad;
	fn_tinylid_detect lid_detect;
	fn_tinylid_free lid_free;
	fn_actaviva_vad vad;
} ohos_sym;

static const char *ohos_tinyasr_open(const char *path) {
	void *h = dlopen(path, RTLD_NOW | RTLD_LOCAL);
	if (!h) {
		const char *e = dlerror();
		return e ? e : "dlopen failed";
	}
#define LOAD_SYM(field, name, type) \
	do { \
		void *p = dlsym(h, name); \
		if (!p) { \
			dlclose(h); \
			return "missing symbol: " name; \
		} \
		ohos_sym.field = (type)p; \
	} while (0)

	LOAD_SYM(version, "tinyasr_version", fn_tinyasr_version);
	LOAD_SYM(load, "tinyasr_load", fn_tinyasr_load);
	LOAD_SYM(set_threads, "tinyasr_set_threads", fn_tinyasr_set_threads);
	LOAD_SYM(free_models, "tinyasr_free", fn_tinyasr_free);
	LOAD_SYM(file_new, "tinyasr_file_new", fn_tinyasr_file_new);
	LOAD_SYM(file_push, "tinyasr_file_push", fn_tinyasr_file_push);
	LOAD_SYM(file_finish, "tinyasr_file_finish", fn_tinyasr_file_finish);
	LOAD_SYM(file_next, "tinyasr_file_next", fn_tinyasr_file_next);
	LOAD_SYM(file_free, "tinyasr_file_free", fn_tinyasr_file_free);
	LOAD_SYM(lid_load, "tinylid_load", fn_tinylid_load);
	LOAD_SYM(lid_set_threads, "tinylid_set_threads", fn_tinylid_set_threads);
	LOAD_SYM(lid_set_vad, "tinylid_set_vad", fn_tinylid_set_vad);
	LOAD_SYM(lid_detect, "tinylid_detect", fn_tinylid_detect);
	LOAD_SYM(lid_free, "tinylid_free", fn_tinylid_free);
	LOAD_SYM(vad, "actaviva_vad", fn_actaviva_vad);
#undef LOAD_SYM
	ohos_sym.handle = h;
	return NULL;
}

static uint32_t ohos_tinyasr_version(void) { return ohos_sym.version(); }
static uintptr_t ohos_tinyasr_load(const uint8_t *asr, size_t asr_len, const uint8_t *vad, size_t vad_len, char *err, size_t err_len) {
	return (uintptr_t)ohos_sym.load(asr, asr_len, vad, vad_len, err, err_len);
}
static void ohos_tinyasr_set_threads(uintptr_t m, uint32_t n) { ohos_sym.set_threads((void *)m, n); }
static void ohos_tinyasr_free(uintptr_t m) { ohos_sym.free_models((void *)m); }
static uintptr_t ohos_tinyasr_file_new(uintptr_t m, const char *lang, uint32_t beam, char *err, size_t err_len) {
	return (uintptr_t)ohos_sym.file_new((const void *)m, lang, beam, err, err_len);
}
static void ohos_tinyasr_file_push(uintptr_t f, const float *pcm, size_t n) { ohos_sym.file_push((void *)f, pcm, n); }
static void ohos_tinyasr_file_finish(uintptr_t f) { ohos_sym.file_finish((void *)f); }
static const char *ohos_tinyasr_file_next(uintptr_t f) { return ohos_sym.file_next((void *)f); }
static void ohos_tinyasr_file_free(uintptr_t f) { ohos_sym.file_free((void *)f); }
static uintptr_t ohos_tinylid_load(const uint8_t *data, size_t n) { return (uintptr_t)ohos_sym.lid_load(data, n); }
static void ohos_tinylid_set_threads(uintptr_t m, uint32_t n) { ohos_sym.lid_set_threads((void *)m, n); }
static int32_t ohos_tinylid_set_vad(uintptr_t m, const uint8_t *vad, size_t n) { return ohos_sym.lid_set_vad((void *)m, vad, n); }
static int32_t ohos_tinylid_detect(uintptr_t m, const float *pcm, size_t n, const char *cand, char *out, size_t out_len, float *p) {
	return ohos_sym.lid_detect((const void *)m, pcm, n, cand, out, out_len, p);
}
static void ohos_tinylid_free(uintptr_t m) { ohos_sym.lid_free((void *)m); }
static int32_t ohos_actaviva_vad(const uint8_t *vad, size_t vad_len, const float *pcm, size_t n, float *out, size_t cap) {
	return ohos_sym.vad(vad, vad_len, pcm, n, out, cap);
}
*/
import "C"

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"unsafe"
)

var (
	bindOnce sync.Once
	bindErr  error
)

func Available() bool { return bind() == nil && api.TinyasrVersion() == 10 }

func bind() error {
	bindOnce.Do(func() {
		bindErr = loadOHOS()
		if bindErr != nil {
			return
		}
		api.TinyasrVersion = func() uint32 { return uint32(C.ohos_tinyasr_version()) }
		api.TinyasrLoad = func(asr *byte, asrLen uintptr, vad *byte, vadLen uintptr, errBuf *byte, errLen uintptr) uintptr {
			return uintptr(C.ohos_tinyasr_load(
				(*C.uint8_t)(unsafe.Pointer(asr)), C.size_t(asrLen),
				(*C.uint8_t)(unsafe.Pointer(vad)), C.size_t(vadLen),
				(*C.char)(unsafe.Pointer(errBuf)), C.size_t(errLen),
			))
		}
		api.TinyasrSetThreads = func(m uintptr, n uint32) {
			C.ohos_tinyasr_set_threads(C.uintptr_t(m), C.uint32_t(n))
		}
		api.TinyasrFree = func(m uintptr) {
			C.ohos_tinyasr_free(C.uintptr_t(m))
		}
		api.TinyasrFileNew = func(m uintptr, lang string, beam uint32, errBuf *byte, errLen uintptr) uintptr {
			cLang := C.CString(lang)
			defer C.free(unsafe.Pointer(cLang))
			return uintptr(C.ohos_tinyasr_file_new(
				C.uintptr_t(m), cLang, C.uint32_t(beam),
				(*C.char)(unsafe.Pointer(errBuf)), C.size_t(errLen),
			))
		}
		api.TinyasrFilePush = func(f uintptr, pcm *float32, n uintptr) {
			C.ohos_tinyasr_file_push(C.uintptr_t(f), (*C.float)(unsafe.Pointer(pcm)), C.size_t(n))
		}
		api.TinyasrFileFinish = func(f uintptr) {
			C.ohos_tinyasr_file_finish(C.uintptr_t(f))
		}
		api.TinyasrFileNext = func(f uintptr) string {
			p := C.ohos_tinyasr_file_next(C.uintptr_t(f))
			if p == nil {
				return ""
			}
			return C.GoString(p)
		}
		api.TinyasrFileFree = func(f uintptr) {
			C.ohos_tinyasr_file_free(C.uintptr_t(f))
		}
		api.TinylidLoad = func(data *byte, n uintptr) uintptr {
			return uintptr(C.ohos_tinylid_load((*C.uint8_t)(unsafe.Pointer(data)), C.size_t(n)))
		}
		api.TinylidSetThreads = func(m uintptr, n uint32) {
			C.ohos_tinylid_set_threads(C.uintptr_t(m), C.uint32_t(n))
		}
		api.TinylidSetVad = func(m uintptr, vad *byte, n uintptr) int32 {
			return int32(C.ohos_tinylid_set_vad(C.uintptr_t(m), (*C.uint8_t)(unsafe.Pointer(vad)), C.size_t(n)))
		}
		api.TinylidDetect = func(m uintptr, pcm *float32, n uintptr, candidates string, out *byte, outLen uintptr, p *float32) int32 {
			var cCand *C.char
			if candidates != "" {
				cCand = C.CString(candidates)
				defer C.free(unsafe.Pointer(cCand))
			}
			return int32(C.ohos_tinylid_detect(
				C.uintptr_t(m), (*C.float)(unsafe.Pointer(pcm)), C.size_t(n),
				cCand, (*C.char)(unsafe.Pointer(out)), C.size_t(outLen), (*C.float)(unsafe.Pointer(p)),
			))
		}
		api.TinylidFree = func(m uintptr) {
			C.ohos_tinylid_free(C.uintptr_t(m))
		}
		api.ActavivaVad = func(vad *byte, vadLen uintptr, pcm *float32, n uintptr, out *float32, cap uintptr) int32 {
			return int32(C.ohos_actaviva_vad(
				(*C.uint8_t)(unsafe.Pointer(vad)), C.size_t(vadLen),
				(*C.float)(unsafe.Pointer(pcm)), C.size_t(n),
				(*C.float)(unsafe.Pointer(out)), C.size_t(cap),
			))
		}
	})
	return bindErr
}

func loadOHOS() error {
	var paths []string
	if env := os.Getenv("MYGO_NATIVE_TINYASR"); env != "" {
		paths = []string{env}
	} else {
		if exe, err := os.Executable(); err == nil {
			paths = append(paths, filepath.Join(filepath.Dir(exe), "libtinyasr.so"))
		}
		paths = append(paths, "libtinyasr.so", "/data/storage/el1/bundle/libs/arm64/libtinyasr.so")
	}
	var lastErr string
	for _, p := range paths {
		cPath := C.CString(p)
		e := C.ohos_tinyasr_open(cPath)
		C.free(unsafe.Pointer(cPath))
		if e == nil {
			return nil
		}
		lastErr = C.GoString(e)
	}
	if lastErr == "" {
		return errors.ErrUnsupported
	}
	return errors.New("tinyasr: " + lastErr)
}
