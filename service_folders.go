package main

// Folders, for the page.

import (
	"github.com/egoist/mygo"

	"actaviva/internal/core"
)

// LibraryChanged is sent when the library's folders change.
var LibraryChanged = mygo.NewEvent[bool]("library:changed")

// Folders are the library's folders by name.
func (Library) Folders() []core.FolderInfo { return core.Folders() }

// AddFolder makes a folder and returns its name as kept.
func (Library) AddFolder(name string) (string, error) { return core.AddFolder(name) }

// RenameFolder renames a folder and returns its name as kept.
func (Library) RenameFolder(old, name string) (string, error) { return core.RenameFolder(old, name) }

// DeleteFolder takes a folder away and returns the recordings that were in
// it, which stay in the library, for RestoreFolder.
func (Library) DeleteFolder(name string) ([]string, error) { return core.DeleteFolder(name) }

// RestoreFolder brings a deleted folder back with its recordings.
func (Library) RestoreFolder(name string, ids []string) error { return core.RestoreFolder(name, ids) }

// MoveToFolder puts recordings in a folder, or in none ("").
func (Library) MoveToFolder(ids []string, folder string) error { return core.MoveToFolder(ids, folder) }
