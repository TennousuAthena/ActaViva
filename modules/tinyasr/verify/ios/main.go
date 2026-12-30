//go:build ios && cgo

package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"unsafe"

	"actaviva/modules/tinyasr/verify"
)

func main() {}

//export VerifyTinyASR
func VerifyTinyASR(packsDir, zhWAV, jaWAV *C.char) *C.char {
	rep, err := verify.Run(context.Background(), C.GoString(packsDir), C.GoString(zhWAV), C.GoString(jaWAV))
	if err != nil {
		return C.CString(fmt.Sprintf(`{"error":%q}`, err.Error()))
	}
	out, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return C.CString(fmt.Sprintf(`{"error":%q}`, err.Error()))
	}
	return C.CString(string(out))
}

//export VerifyTinyASRFree
func VerifyTinyASRFree(p *C.char) {
	C.free(unsafe.Pointer(p))
}
