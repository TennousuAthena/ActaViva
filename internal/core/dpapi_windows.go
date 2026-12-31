//go:build windows

package core

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// NewDPAPISecretStore creates a per-(machine, Windows user) DPAPI secret store
// inside dir (<dir>/<slot>.dpapi) so portable folders moved across PCs keep each
// machine's encrypted keys isolated without overwriting one another.
func NewDPAPISecretStore(dir string) *EncryptedSecretStore {
	return NewEncryptedSecretStore(dir, portableSecretSlot(), dpapiProtect, dpapiUnprotect)
}

func portableSecretSlot() string {
	var machineID, userSID string
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		if v, _, err := k.GetStringValue("MachineGuid"); err == nil {
			machineID = v
		}
		_ = k.Close()
	}
	if machineID == "" {
		machineID, _ = os.Hostname()
	}
	if user, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil && user != nil && user.User.Sid != nil {
		userSID = user.User.Sid.String()
	}
	sum := sha256.Sum256([]byte("actaviva-portable-dpapi-v1\x00" + machineID + "\x00" + userSID))
	return hex.EncodeToString(sum[:12])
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
