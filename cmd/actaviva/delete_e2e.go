//go:build e2e

package main

import (
	"context"
	"os"
	"strings"
)

// Automation builds can set ACTAVIVA_E2E_DELETE_CHOICE to "confirm", "cancel",
// or a file path containing either word so UI tests can exercise both branches
// of Library.Delete without blocking on a native modal sheet.
func init() {
	spec := os.Getenv("ACTAVIVA_E2E_DELETE_CHOICE")
	if spec == "" {
		return
	}
	orig := confirmDelete
	confirmDelete = func(ctx context.Context, title string) (bool, error) {
		choice := strings.TrimSpace(spec)
		if choice != "confirm" && choice != "cancel" {
			data, err := os.ReadFile(choice)
			if err != nil {
				return orig(ctx, title)
			}
			choice = strings.TrimSpace(string(data))
		}
		switch choice {
		case "confirm":
			return true, nil
		case "cancel":
			return false, nil
		default:
			return orig(ctx, title)
		}
	}
}
