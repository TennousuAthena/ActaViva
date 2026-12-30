package tinyasr

import (
	"os"
	"testing"
)

func TestABI(t *testing.T) {
	if os.Getenv("MYGO_NATIVE_TINYASR") == "" {
		t.Skip("set MYGO_NATIVE_TINYASR")
	}
	if err := library.Bind(&api); err != nil {
		t.Fatal(err)
	}
	if !Available() {
		t.Fatal("TinyASR ABI version mismatch")
	}
}
