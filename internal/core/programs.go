package core

import (
	"context"
	"os/exec"
)

// Programs says whether this app may start other programs. Phones and
// tablets forbid it. Every program the library runs goes through here.
var Programs = true

func lookPath(name string) (string, error) {
	if !Programs {
		return "", exec.ErrNotFound
	}
	return exec.LookPath(name)
}

func program(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	if !Programs {
		cmd.Err = exec.ErrNotFound
	}
	return cmd
}
