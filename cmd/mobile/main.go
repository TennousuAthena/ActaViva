//go:build mobile

// The library for the native phone and tablet clients, in their process:
// a c-archive on iOS, a c-shared library on Android and HarmonyOS. Every
// function returns at once except ActaVivaOpen and ActaVivaClose, which the
// client calls off its main thread. internal/mobile describes the messages.
package main

/*
#include <stdint.h>
#include <stdlib.h>

// Gets one message at a time, from any thread. Copy the bytes before returning.
typedef void (*ActaVivaSink)(int32_t kind, int64_t id, const char *data, int64_t size);

static inline void actaviva_send(ActaVivaSink sink, int32_t kind, int64_t id, const void *data, int64_t size) {
	sink(kind, id, (const char *)data, size);
}
*/
import "C"

import (
	"encoding/json"

	_ "time/tzdata"
	"unsafe"

	"actaviva/internal/mobile"
)

func main() {}

// ActaVivaOpen returns NULL, or a message to free with ActaVivaFree.
//
//export ActaVivaOpen
func ActaVivaOpen(options *C.char, sink C.ActaVivaSink) *C.char {
	var o mobile.Options
	if err := json.Unmarshal([]byte(C.GoString(options)), &o); err != nil {
		return C.CString(err.Error())
	}
	_, err := mobile.Open(o, func(kind mobile.Kind, id int64, data []byte) {
		C.actaviva_send(sink, C.int32_t(kind), C.int64_t(id), unsafe.Pointer(unsafe.SliceData(data)), C.int64_t(len(data)))
	})
	if err != nil {
		return C.CString(err.Error())
	}

	return nil
}

//export ActaVivaCall
func ActaVivaCall(id C.int64_t, method, args *C.char) {
	if s := mobile.Current(); s != nil {
		s.Call(int64(id), C.GoString(method), []byte(C.GoString(args)))
	}
}

//export ActaVivaCancel
func ActaVivaCancel(id C.int64_t) {
	if s := mobile.Current(); s != nil {
		s.Cancel(int64(id))
	}
}

//export ActaVivaAnswer
func ActaVivaAnswer(id C.int64_t, data *C.char) {
	if s := mobile.Current(); s != nil {
		s.Answer(int64(id), []byte(C.GoString(data)))
	}
}

//export ActaVivaAdvance
func ActaVivaAdvance(id C.int64_t, done C.double) {
	if s := mobile.Current(); s != nil {
		s.Advance(int64(id), float64(done))
	}
}

//export ActaVivaClose
func ActaVivaClose() {
	if s := mobile.Current(); s != nil {
		s.Close()
	}
}

//export ActaVivaFree
func ActaVivaFree(p *C.char) { C.free(unsafe.Pointer(p)) }
