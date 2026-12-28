package main

import (
	"context"
	"os"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
)

func (Library) Project() core.ProjectInfo { return core.Project() }

func (Library) CheckUpdate(ctx context.Context) (core.UpdateResult, error) {
	return core.CheckUpdate(ctx)
}

// The page selects a destination, never a URL from an HTTP response.
func (Library) OpenProject(page string) error {
	p := core.Project()
	switch page {
	case "website":
		return mygo.Shell.OpenExternal(p.Website)
	case "github":
		return mygo.Shell.OpenExternal(p.GitHub)
	case "releases":
		return mygo.Shell.OpenExternal(p.Releases)
	case "latest":
		return mygo.Shell.OpenExternal(p.Releases + "/latest")
	default:
		return os.ErrInvalid
	}
}
