//go:build !harmony && !mobile

// Package sqlite keeps the same single-connection store on all platforms.
package sqlite

import "github.com/egoist/mygo/plugins/sqlite"

type DB = sqlite.DB
type Tx = sqlite.Tx
type Rows = sqlite.Rows
type Result = sqlite.Result
type OpenOptions = sqlite.OpenOptions

var Open = sqlite.Open
