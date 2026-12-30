//go:build ios && cgo

package tinyasr

/*
#include "rust/include/tinyasr.h"
#include "rust/include/tinylid.h"
#include <stdlib.h>

extern int32_t actaviva_vad(const uint8_t *data, size_t len, const float *audio, size_t n, float *out, size_t capacity);

static uint32_t ios_tinyasr_version(void) { return tinyasr_version(); }
static uintptr_t ios_tinyasr_load(const uint8_t *asr, size_t asr_len, const uint8_t *vad, size_t vad_len, char *err, size_t err_len) {
	return (uintptr_t)tinyasr_load(asr, asr_len, vad, vad_len, err, err_len);
}
static void ios_tinyasr_set_threads(uintptr_t m, uint32_t n) { tinyasr_set_threads((tinyasr_models *)m, n); }
static void ios_tinyasr_free(uintptr_t m) { tinyasr_free((tinyasr_models *)m); }
static uintptr_t ios_tinyasr_file_new(uintptr_t m, const char *lang, uint32_t beam, char *err, size_t err_len) {
	return (uintptr_t)tinyasr_file_new((const tinyasr_models *)m, lang, beam, err, err_len);
}
static void ios_tinyasr_file_push(uintptr_t f, const float *pcm, size_t n) { tinyasr_file_push((tinyasr_file *)f, pcm, n); }
static void ios_tinyasr_file_finish(uintptr_t f) { tinyasr_file_finish((tinyasr_file *)f); }
static const char *ios_tinyasr_file_next(uintptr_t f) { return tinyasr_file_next((tinyasr_file *)f); }
static void ios_tinyasr_file_free(uintptr_t f) { tinyasr_file_free((tinyasr_file *)f); }
static uintptr_t ios_tinylid_load(const uint8_t *data, size_t n) { return (uintptr_t)tinylid_load(data, n); }
static void ios_tinylid_set_threads(uintptr_t m, uint32_t n) { tinylid_set_threads((TinylidModel *)m, n); }
static int32_t ios_tinylid_set_vad(uintptr_t m, const uint8_t *vad, size_t n) { return tinylid_set_vad((TinylidModel *)m, vad, n); }
static int32_t ios_tinylid_detect(uintptr_t m, const float *pcm, size_t n, const char *cand, char *out, size_t out_len, float *p) {
	return tinylid_detect((const TinylidModel *)m, pcm, n, cand, out, out_len, p);
}
static void ios_tinylid_free(uintptr_t m) { tinylid_free((TinylidModel *)m); }
static int32_t ios_actaviva_vad(const uint8_t *vad, size_t vad_len, const float *pcm, size_t n, float *out, size_t cap) {
	return actaviva_vad(vad, vad_len, pcm, n, out, cap);
}
*/
import "C"

import (
	"sync"
	"unsafe"
)

var bindOnce sync.Once

func Available() bool { return bind() == nil && api.TinyasrVersion() == 10 }

func bind() error {
	bindOnce.Do(func() {
		api.TinyasrVersion = func() uint32 { return uint32(C.ios_tinyasr_version()) }
		api.TinyasrLoad = func(asr *byte, asrLen uintptr, vad *byte, vadLen uintptr, errBuf *byte, errLen uintptr) uintptr {
			return uintptr(C.ios_tinyasr_load(
				(*C.uint8_t)(unsafe.Pointer(asr)), C.size_t(asrLen),
				(*C.uint8_t)(unsafe.Pointer(vad)), C.size_t(vadLen),
				(*C.char)(unsafe.Pointer(errBuf)), C.size_t(errLen),
			))
		}
		api.TinyasrSetThreads = func(m uintptr, n uint32) {
			C.ios_tinyasr_set_threads(C.uintptr_t(m), C.uint32_t(n))
		}
		api.TinyasrFree = func(m uintptr) {
			C.ios_tinyasr_free(C.uintptr_t(m))
		}
		api.TinyasrFileNew = func(m uintptr, lang string, beam uint32, errBuf *byte, errLen uintptr) uintptr {
			cLang := C.CString(lang)
			defer C.free(unsafe.Pointer(cLang))
			return uintptr(C.ios_tinyasr_file_new(
				C.uintptr_t(m), cLang, C.uint32_t(beam),
				(*C.char)(unsafe.Pointer(errBuf)), C.size_t(errLen),
			))
		}
		api.TinyasrFilePush = func(f uintptr, pcm *float32, n uintptr) {
			C.ios_tinyasr_file_push(C.uintptr_t(f), (*C.float)(unsafe.Pointer(pcm)), C.size_t(n))
		}
		api.TinyasrFileFinish = func(f uintptr) {
			C.ios_tinyasr_file_finish(C.uintptr_t(f))
		}
		api.TinyasrFileNext = func(f uintptr) string {
			p := C.ios_tinyasr_file_next(C.uintptr_t(f))
			if p == nil {
				return ""
			}
			return C.GoString(p)
		}
		api.TinyasrFileFree = func(f uintptr) {
			C.ios_tinyasr_file_free(C.uintptr_t(f))
		}
		api.TinylidLoad = func(data *byte, n uintptr) uintptr {
			return uintptr(C.ios_tinylid_load((*C.uint8_t)(unsafe.Pointer(data)), C.size_t(n)))
		}
		api.TinylidSetThreads = func(m uintptr, n uint32) {
			C.ios_tinylid_set_threads(C.uintptr_t(m), C.uint32_t(n))
		}
		api.TinylidSetVad = func(m uintptr, vad *byte, n uintptr) int32 {
			return int32(C.ios_tinylid_set_vad(C.uintptr_t(m), (*C.uint8_t)(unsafe.Pointer(vad)), C.size_t(n)))
		}
		api.TinylidDetect = func(m uintptr, pcm *float32, n uintptr, candidates string, out *byte, outLen uintptr, p *float32) int32 {
			var cCand *C.char
			if candidates != "" {
				cCand = C.CString(candidates)
				defer C.free(unsafe.Pointer(cCand))
			}
			return int32(C.ios_tinylid_detect(
				C.uintptr_t(m), (*C.float)(unsafe.Pointer(pcm)), C.size_t(n),
				cCand, (*C.char)(unsafe.Pointer(out)), C.size_t(outLen), (*C.float)(unsafe.Pointer(p)),
			))
		}
		api.TinylidFree = func(m uintptr) {
			C.ios_tinylid_free(C.uintptr_t(m))
		}
		api.ActavivaVad = func(vad *byte, vadLen uintptr, pcm *float32, n uintptr, out *float32, cap uintptr) int32 {
			return int32(C.ios_actaviva_vad(
				(*C.uint8_t)(unsafe.Pointer(vad)), C.size_t(vadLen),
				(*C.float)(unsafe.Pointer(pcm)), C.size_t(n),
				(*C.float)(unsafe.Pointer(out)), C.size_t(cap),
			))
		}
	})
	return nil
}
