package main

// Folders, for the page.

import (
	"strings"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
)

// LibraryChanged is sent when the library's folders change.
var LibraryChanged = mygo.NewEvent[bool]("library:changed")

// Folders are the library's folders by name.
func (Library) Folders() []core.FolderInfo { return core.Folders() }

// NewFolder makes a folder, inside parent when given, and returns its path.
func (Library) NewFolder(parent, name string) (string, error) { return core.NewFolder(parent, name) }

// RenameFolder gives a folder another name and returns its path.
func (Library) RenameFolder(path, name string) (string, error) { return core.RenameFolder(path, name) }

// MoveFolder puts a folder inside another, or in none (""), and returns its path.
func (Library) MoveFolder(path, parent string) (string, error) {
	name := path[strings.LastIndex(path, "/")+1:]
	if parent != "" {
		name = parent + "/" + name
	}
	return core.MoveFolder(path, name)
}

// DeleteFolder takes a folder away and the ones inside it, and returns what
// they were, for RestoreFolder. The recordings stay in the library.
func (Library) DeleteFolder(path string) (core.FolderGone, error) { return core.DeleteFolder(path) }

// RestoreFolder brings a deleted folder back with what was in it.
func (Library) RestoreFolder(gone core.FolderGone) error { return core.RestoreFolder(gone) }

// MoveToFolder puts recordings in a folder, or in none ("").
func (Library) MoveToFolder(ids []string, folder string) error { return core.MoveToFolder(ids, folder) }
