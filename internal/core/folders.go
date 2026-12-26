package core

// Folders hold recordings, one level deep: a recording is in one folder or
// in none, beside its kind and tags. A folder can be empty; taking one away
// leaves its recordings in the library.

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/sqlite"
)

// FolderInfo is a folder and how many recordings are in it.
type FolderInfo struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// maxFolderName is how many characters a folder's name takes.
const maxFolderName = 24

func cleanFolder(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", errors.New("请填写文件夹名称")
	}
	if utf8.RuneCountInString(name) > maxFolderName {
		return "", fmt.Errorf("文件夹名称最多 %d 个字", maxFolderName)
	}
	return name, nil
}

func hasFolder(name string) bool {
	row, _ := DB.Q1("SELECT 1 AS x FROM folders WHERE name=?", name)
	return row != nil
}

// Folders are the library's folders by name, 第 2 讲 before 第 10 讲.
func Folders() []FolderInfo {
	rows, _ := DB.Q("SELECT f.name, count(r.id) AS c FROM folders f LEFT JOIN recordings r ON r.folder=f.name GROUP BY f.name")
	out := []FolderInfo{}
	for _, r := range rows {
		out = append(out, FolderInfo{Name: r.S("name"), Count: int(r.I("c"))})
	}
	sort.Slice(out, func(i, j int) bool { return folderKey(out[i].Name) < folderKey(out[j].Name) })
	return out
}

// folderKey sorts names by pinyin and by the value of their numbers.
func folderKey(name string) string {
	var b strings.Builder
	digits := ""
	flush := func() {
		if digits != "" {
			n := strings.TrimLeft(digits, "0")
			b.WriteString(strings.Repeat("0", max(0, 12-len(n))) + n)
			digits = ""
		}
	}
	for _, r := range name {
		if r >= '0' && r <= '9' {
			digits += string(r)
			continue
		}
		flush()
		if k := PinyinKey(string(r)); k != "" {
			b.WriteString(k + " ")
		} else {
			b.WriteRune(r)
		}
	}
	flush()
	return strings.ToLower(b.String()) + "\x00" + name
}

// AddFolder makes a folder and returns its name as kept.
func AddFolder(name string) (string, error) {
	name, err := cleanFolder(name)
	if err != nil {
		return "", err
	}
	if hasFolder(name) {
		return "", fmt.Errorf("文件夹「%s」已存在", name)
	}
	if _, err := DB.X("INSERT INTO folders(name, created_at) VALUES(?,?)", name, NowISO()); err != nil {
		return "", err
	}
	changedLibrary()
	return name, nil
}

// RenameFolder renames a folder; its recordings stay in it.
func RenameFolder(old, name string) (string, error) {
	name, err := cleanFolder(name)
	if err != nil {
		return "", err
	}
	if !hasFolder(old) {
		return "", fmt.Errorf("文件夹「%s」不存在", old)
	}
	if name == old {
		return name, nil
	}
	if hasFolder(name) {
		return "", fmt.Errorf("文件夹「%s」已存在", name)
	}
	ids := inFolder(old)
	err = DB.Tx(func(tx *sqlite.Tx) error {
		if _, err := TxX(tx, "UPDATE folders SET name=? WHERE name=?", name, old); err != nil {
			return err
		}
		_, err := TxX(tx, "UPDATE recordings SET folder=? WHERE folder=?", name, old)
		return err
	})
	if err != nil {
		return "", err
	}
	refiled(ids)
	return name, nil
}

// DeleteFolder takes a folder away and returns the recordings that were in
// it, which stay in the library.
func DeleteFolder(name string) ([]string, error) {
	if !hasFolder(name) {
		return nil, fmt.Errorf("文件夹「%s」不存在", name)
	}
	ids := inFolder(name)
	err := DB.Tx(func(tx *sqlite.Tx) error {
		if _, err := TxX(tx, "DELETE FROM folders WHERE name=?", name); err != nil {
			return err
		}
		_, err := TxX(tx, "UPDATE recordings SET folder='' WHERE folder=?", name)
		return err
	})
	if err != nil {
		return nil, err
	}
	refiled(ids)
	return ids, nil
}

// RestoreFolder brings a deleted folder back with the recordings it had;
// one put in another folder since stays there.
func RestoreFolder(name string, ids []string) error {
	if !hasFolder(name) {
		if _, err := AddFolder(name); err != nil {
			return err
		}
	}
	back := []string{}
	for _, id := range ids {
		if r := GetRec(id); r != nil && r.Folder == "" {
			back = append(back, id)
		}
	}
	return MoveToFolder(back, name)
}

// MoveToFolder puts recordings in a folder, or in none ("").
func MoveToFolder(ids []string, folder string) error {
	if folder != "" && !hasFolder(folder) {
		return fmt.Errorf("文件夹「%s」不存在", folder)
	}
	for _, id := range ids {
		if GetRec(id) == nil {
			return errNoRec
		}
	}
	err := DB.Tx(func(tx *sqlite.Tx) error {
		for _, id := range ids {
			if _, err := TxX(tx, "UPDATE recordings SET folder=? WHERE id=?", folder, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	refiled(ids)
	return nil
}

// FileNew puts recordings just made or imported in the folder the user had
// open; one that is in a folder already stays there.
func FileNew(ids []string, folder string) {
	if folder == "" || !hasFolder(folder) {
		return
	}
	loose := []string{}
	for _, id := range ids {
		if r := GetRec(id); r != nil && r.Folder == "" {
			loose = append(loose, id)
		}
	}
	_ = MoveToFolder(loose, folder)
}

func inFolder(name string) []string {
	rows, _ := DB.Q("SELECT id FROM recordings WHERE folder=?", name)
	ids := []string{}
	for _, r := range rows {
		ids = append(ids, r.S("id"))
	}
	return ids
}

// refiled brings up to date what shows a recording's folder.
func refiled(ids []string) {
	for _, id := range ids {
		_, _ = WriteFolder(id)
		changed(id)
	}
	changedLibrary()
}

// MARK: - Changes made by another process

// OnLibraryChange, when set, hears about changes to the library that are not
// of one recording: a folder made, renamed or taken away.
var OnLibraryChange func()

func changedLibrary() {
	if OnLibraryChange != nil {
		OnLibraryChange()
	}
}

// Touch says a recording changed, or something else of the library (""), to
// the app, when the change is made in another process.
func Touch(id string) { _, _ = DB.X("INSERT OR IGNORE INTO touched(rec_id) VALUES(?)", id) }

// TakeTouched are the recordings another process changed since last asked.
func TakeTouched() []string {
	if row, _ := DB.Q1("SELECT 1 AS x FROM touched LIMIT 1"); row == nil {
		return nil
	}
	ids := []string{}
	_ = DB.Tx(func(tx *sqlite.Tx) error {
		rows, err := TxQ(tx, "SELECT rec_id FROM touched")
		if err != nil {
			return err
		}
		for _, r := range rows {
			ids = append(ids, r.S("rec_id"))
		}
		_, err = TxX(tx, "DELETE FROM touched")
		return err
	})
	return ids
}
