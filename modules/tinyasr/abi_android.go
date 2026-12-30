//go:build android

package tinyasr

/*
#cgo LDFLAGS: -ltinyasr
#include <stdlib.h>
#include "rust/include/tinyasr.h"
#include "rust/include/tinylid.h"
extern int32_t actaviva_vad(const uint8_t*, size_t, const float*, size_t, float*, size_t);
// Only Rust owns these allocations. No Go pointers are retained by the ABI.
static tinyasr_models *model_at(uintptr_t p) { return (tinyasr_models *)p; }
static tinyasr_file *file_at(uintptr_t p) { return (tinyasr_file *)p; }
static TinylidModel *lid_at(uintptr_t p) { return (TinylidModel *)p; }
*/
import "C"
import "unsafe"

func bytesAt(p *byte) *C.uint8_t    { return (*C.uint8_t)(unsafe.Pointer(p)) }
func samplesAt(p *float32) *C.float { return (*C.float)(unsafe.Pointer(p)) }
func Available() bool               { return C.tinyasr_version() == 10 }
func init() {
	api.TinyasrLoad = func(m *byte, n uintptr, v *byte, l uintptr, _ *byte, _ uintptr) uintptr {
		return uintptr(unsafe.Pointer(C.tinyasr_load(bytesAt(m), C.size_t(n), bytesAt(v), C.size_t(l), nil, 0)))
	}
	api.TinyasrSetThreads = func(m uintptr, n uint32) { C.tinyasr_set_threads(C.model_at(C.uintptr_t(m)), C.uint32_t(n)) }
	api.TinyasrFree = func(m uintptr) { C.tinyasr_free(C.model_at(C.uintptr_t(m))) }
	api.TinyasrFileNew = func(m uintptr, s string, b uint32, _ *byte, _ uintptr) uintptr {
		lang := C.CString(s)
		defer C.free(unsafe.Pointer(lang))
		return uintptr(unsafe.Pointer(C.tinyasr_file_new(C.model_at(C.uintptr_t(m)), lang, C.uint32_t(b), nil, 0)))
	}
	api.TinyasrFilePush = func(f uintptr, p *float32, n uintptr) {
		C.tinyasr_file_push(C.file_at(C.uintptr_t(f)), samplesAt(p), C.size_t(n))
	}
	api.TinyasrFileFinish = func(f uintptr) { C.tinyasr_file_finish(C.file_at(C.uintptr_t(f))) }
	api.TinyasrFileNext = func(f uintptr) string { return C.GoString(C.tinyasr_file_next(C.file_at(C.uintptr_t(f)))) }
	api.TinyasrFileFree = func(f uintptr) { C.tinyasr_file_free(C.file_at(C.uintptr_t(f))) }
	api.TinylidLoad = func(b *byte, n uintptr) uintptr {
		return uintptr(unsafe.Pointer(C.tinylid_load(bytesAt(b), C.size_t(n))))
	}
	api.TinylidSetThreads = func(m uintptr, n uint32) { C.tinylid_set_threads(C.lid_at(C.uintptr_t(m)), C.uint32_t(n)) }
	api.TinylidSetVad = func(m uintptr, p *byte, n uintptr) int32 {
		return int32(C.tinylid_set_vad(C.lid_at(C.uintptr_t(m)), bytesAt(p), C.size_t(n)))
	}
	api.TinylidDetect = func(m uintptr, p *float32, n uintptr, s string, out *byte, l uintptr, score *float32) int32 {
		langs := C.CString(s)
		defer C.free(unsafe.Pointer(langs))
		return int32(C.tinylid_detect(C.lid_at(C.uintptr_t(m)), samplesAt(p), C.size_t(n), langs, (*C.char)(unsafe.Pointer(out)), C.size_t(l), samplesAt(score)))
	}
	api.TinylidFree = func(m uintptr) { C.tinylid_free(C.lid_at(C.uintptr_t(m))) }
	api.ActavivaVad = func(b *byte, n uintptr, p *float32, l uintptr, out *float32, count uintptr) int32 {
		return int32(C.actaviva_vad(bytesAt(b), C.size_t(n), samplesAt(p), C.size_t(l), samplesAt(out), C.size_t(count)))
	}
}
