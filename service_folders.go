package main

// Folders and what agents may do, for the page.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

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

// SetAgentAccess says what agents may do: "" reads and manages, "read" only
// reads, "off" neither.
func (Library) SetAgentAccess(mode string) error {
	if mode != "" && mode != "read" && mode != "off" {
		return errors.New("未知的权限")
	}
	_, err := core.UpdateSettings(func(s *core.Settings) { s.Agent = mode })
	return err
}

// AgentSetup is how to connect an agent to the library's MCP server.
type AgentSetup struct {
	Claude string `json:"claude"`
	Codex  string `json:"codex"`
	JSON   string `json:"json"`
}

// AgentSetup gives the commands that connect Claude Code and Codex, and the
// configuration other agents take.
func (Library) AgentSetup() (AgentSetup, error) {
	exe, err := os.Executable()
	if err != nil {
		return AgentSetup{}, err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	command, _ := json.Marshal(exe)
	config := "{\n  \"mcpServers\": {\n    \"actaviva\": {\n      \"command\": " + string(command) + ",\n      \"args\": [\"mcp\"]\n    }\n  }\n}"
	return AgentSetup{Claude: "claude mcp add --scope user actaviva -- " + shellQuote(exe) + " mcp",
		Codex: "codex mcp add actaviva -- " + shellQuote(exe) + " mcp", JSON: config}, nil
}

// shellQuote quotes a path for a shell when it needs it.
func shellQuote(s string) string {
	if strings.ContainsAny(s, " '\"$`\\()&;*?[]#~<>|!") {
		if os.PathSeparator == '\\' {
			return `"` + s + `"`
		}
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	return s
}
