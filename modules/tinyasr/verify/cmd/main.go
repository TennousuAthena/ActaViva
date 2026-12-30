//go:build !ios

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"actaviva/modules/tinyasr/verify"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintf(os.Stderr, "usage: %s <packs-dir> <zh.wav> <ja.wav>\n", os.Args[0])
		os.Exit(2)
	}
	rep, err := verify.Run(context.Background(), os.Args[1], os.Args[2], os.Args[3])
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}
	out, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(out))
}
