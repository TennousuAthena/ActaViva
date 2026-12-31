//go:build windows

package core

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// NewDPAPISecretStore creates a current-user Windows DPAPI secret store for
// portable installations so API keys stay encrypted even on FAT32/exFAT drives.
func NewDPAPISecretStore(path string) *EncryptedSecretStore {
	return NewEncryptedSecretStore(path, dpapiProtect, dpapiUnprotect)
}

func dpapiProtect(plain []byte) ([]byte, error) {
	var in windows.DataBlob
	if len(plain) > 0 {
		in.Data = &plain[0]
		in.Size = uint32(len(plain))
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	res := make([]byte, out.Size)
	if out.Size > 0 {
		copy(res, unsafe.Slice(out.Data, out.Size))
	}
	return res, nil
}

func dpapiUnprotect(cipher []byte) ([]byte, error) {
	var in windows.DataBlob
	if len(cipher) > 0 {
		in.Data = &cipher[0]
		in.Size = uint32(len(cipher))
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	res := make([]byte, out.Size)
	if out.Size > 0 {
		copy(res, unsafe.Slice(out.Data, out.Size))
	}
	return res, nil
}
