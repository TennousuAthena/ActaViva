//go:build !android && !ios && !(linux && ohos)

package tinyasr

import (
	_ "embed"
	"github.com/egoist/mygo/ffi"
)

//go:embed mygo-plugin.json
var manifest []byte
var library = ffi.New("tinyasr", manifest)

func Available() bool { return library.Bind(&api) == nil && api.TinyasrVersion() == 10 }
