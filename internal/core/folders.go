package core

// Folders hold recordings, two levels deep: a folder, and folders inside it
// (摄影课/第一学期). A recording is in one folder or in none, beside its kind
// and tags. A folder can be empty; taking one away leaves its recordings in
// the library. A folder is kept by its path, so names hold no "/".

import (
	"actaviva/internal/i18n"
	"sort"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
)

// FolderInfo is a folder and how many recordings are in it, those of the
// folders inside it too.
type FolderInfo struct {
	// Path names it: its name, after its parent's and a "/" when it is in one.
	Path   string `json:"path"`
	Name   string `json:"name"`
	Parent string `json:"parent"`
	Count  int    `json:"count"`
}

// maxFolderName is how many characters a folder's name takes.
const maxFolderName = 24

var errDeepFolder = i18n.Error("文件夹最多两级")

func cleanFolderName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "":
		return "", i18n.Error("请填写文件夹名称")
	case strings.Contains(name, "/"):
		return "", i18n.Error("文件夹名称不能包含「/」")
	case nameLen(name) > maxFolderName:
		return "", i18n.Error("文件夹名称最多 %d 个字", maxFolderName)
	}
	return name, nil
}

// cleanFolder is a folder's path, each of its names in order.
func cleanFolder(path string) (string, error) {
	names := strings.Split(path, "/")
	if len(names) > 2 {
		return "", errDeepFolder
	}
	for i := range names {
		var err error
		if names[i], err = cleanFolderName(names[i]); err != nil {
			return "", err
		}
	}
	return strings.Join(names, "/"), nil
}

// splitFolder is a folder's parent, "" for none, and its own name.
func splitFolder(path string) (parent, name string) {
	if p, n, ok := strings.Cut(path, "/"); ok {
		return p, n
	}
	return "", path
}

// InFolder says whether a recording's folder is path or inside it.
func InFolder(folder, path string) bool {
	return folder == path || strings.HasPrefix(folder, path+"/")
}

func hasFolder(path string) bool {
	row, _ := DB.Q1("SELECT 1 AS x FROM folders WHERE name=?", path)
	return row != nil
}

func folderPaths() []string {
	rows, _ := DB.Q("SELECT name FROM folders")
	out := []string{}
	for _, r := range rows {
		out = append(out, r.S("name"))
	}
	return out
}

// Folders are the library's folders by name, 第 2 讲 before 第 10 讲, each
// followed by the ones inside it.
func Folders() []FolderInfo {
	rows, _ := DB.Q("SELECT folder, count(*) AS c FROM recordings WHERE folder!='' GROUP BY folder")
	out := []FolderInfo{}
	for _, path := range folderPaths() {
		f := FolderInfo{Path: path}
		f.Parent, f.Name = splitFolder(path)
		for _, r := range rows {
			if InFolder(r.S("folder"), path) {
				f.Count += int(r.I("c"))
			}
		}
		out = append(out, f)
	}
	key := func(f FolderInfo) string {
		if f.Parent == "" {
			return folderKey(f.Name)
		}
		return folderKey(f.Parent) + "\x01" + folderKey(f.Name)
	}
	sort.Slice(out, func(i, j int) bool { return key(out[i]) < key(out[j]) })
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

// NewFolder makes a folder, inside parent when given, and returns its path.
func NewFolder(parent, name string) (string, error) {
	name, err := cleanFolderName(name)
	if err != nil {
		return "", err
	}
	if parent != "" {
		if strings.Contains(parent, "/") {
			return "", errDeepFolder
		}
		if !hasFolder(parent) {
			return "", i18n.Error("文件夹「%s」不存在", parent)
		}
		name = parent + "/" + name
	}
	return AddFolder(name)
}

// AddFolder makes a folder by its path, and the one it is in when that isn't
// there, and returns the path as kept.
func AddFolder(path string) (string, error) {
	path, err := cleanFolder(path)
	if err != nil {
		return "", err
	}
	if hasFolder(path) {
		return "", i18n.Error("文件夹「%s」已存在", path)
	}
	if err := DB.Tx(func(tx *sqlite.Tx) error { return addFolder(tx, path) }); err != nil {
		return "", err
	}
	changedLibrary()
	return path, nil
}

func addFolder(tx *sqlite.Tx, path string) error {
	if parent, _ := splitFolder(path); parent != "" {
		if err := addFolder(tx, parent); err != nil {
			return err
		}
	}
	_, err := TxX(tx, "INSERT OR IGNORE INTO folders(name, created_at) VALUES(?,?)", path, NowISO())
	return err
}

// EnsureFolder is a folder by its path, made when there is none.
func EnsureFolder(path string) (string, error) {
	path, err := cleanFolder(path)
	if err != nil || hasFolder(path) {
		return path, err
	}
	return AddFolder(path)
}

// RenameFolder gives a folder another name, where it is.
func RenameFolder(path, name string) (string, error) {
	name, err := cleanFolderName(name)
	if err != nil {
		return "", err
	}
	if parent, _ := splitFolder(path); parent != "" {
		name = parent + "/" + name
	}
	return MoveFolder(path, name)
}

// MoveFolder gives a folder another path, and with it the folders inside;
// its recordings stay in it.
func MoveFolder(old, path string) (string, error) {
	path, err := cleanFolder(path)
	if err != nil {
		return "", err
	}
	if !hasFolder(old) {
		return "", i18n.Error("文件夹「%s」不存在", old)
	}
	if path == old {
		return path, nil
	}
	if hasFolder(path) {
		return "", i18n.Error("文件夹「%s」已存在", path)
	}
	parent, _ := splitFolder(path)
	if parent != "" && (parent == old || !hasFolder(parent)) {
		return "", i18n.Error("文件夹「%s」不存在", parent)
	}
	moved := []string{}
	for _, f := range folderPaths() {
		if InFolder(f, old) {
			if f != old && parent != "" {
				return "", errDeepFolder
			}
			moved = append(moved, f)
		}
	}
	ids := inFolder(old)
	err = DB.Tx(func(tx *sqlite.Tx) error {
		for _, f := range moved {
			to := path + strings.TrimPrefix(f, old)
			if _, err := TxX(tx, "UPDATE folders SET name=? WHERE name=?", to, f); err != nil {
				return err
			}
			if _, err := TxX(tx, "UPDATE recordings SET folder=? WHERE folder=?", to, f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	refiled(ids)
	return path, nil
}

// FolderGone is what a folder taken away was, for RestoreFolder: its path
// and those inside it, and the folder each of its recordings was in.
type FolderGone struct {
	Paths      []string          `json:"paths"`
	Recordings map[string]string `json:"recordings"`
}

// DeleteFolder takes a folder away and the folders inside it. Its recordings
// stay in the library: in the folder it was in, or in none.
func DeleteFolder(path string) (FolderGone, error) {
	gone := FolderGone{Paths: []string{}, Recordings: map[string]string{}}
	if !hasFolder(path) {
		return gone, i18n.Error("文件夹「%s」不存在", path)
	}
	for _, f := range folderPaths() {
		if InFolder(f, path) {
			gone.Paths = append(gone.Paths, f)
		}
	}
	sort.Strings(gone.Paths)
	ids := inFolder(path)
	for _, id := range ids {
		gone.Recordings[id] = GetRec(id).Folder
	}
	parent, _ := splitFolder(path)
	err := DB.Tx(func(tx *sqlite.Tx) error {
		for _, f := range gone.Paths {
			if _, err := TxX(tx, "DELETE FROM folders WHERE name=?", f); err != nil {
				return err
			}
			if _, err := TxX(tx, "UPDATE recordings SET folder=? WHERE folder=?", parent, f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return gone, err
	}
	refiled(ids)
	return gone, nil
}

// RestoreFolder brings back a folder taken away, with the ones inside it and
// its recordings; one put in another folder since stays there.
func RestoreFolder(gone FolderGone) error {
	if len(gone.Paths) == 0 {
		return nil
	}
	parent, _ := splitFolder(gone.Paths[0])
	ids := []string{}
	err := DB.Tx(func(tx *sqlite.Tx) error {
		for _, f := range gone.Paths {
			if err := addFolder(tx, f); err != nil {
				return err
			}
		}
		for id, folder := range gone.Recordings {
			res, err := TxX(tx, "UPDATE recordings SET folder=? WHERE id=? AND folder=?", folder, id, parent)
			if err != nil {
				return err
			}
			if res.Changes > 0 {
				ids = append(ids, id)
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

// MoveToFolder puts recordings in a folder, or in none ("").
func MoveToFolder(ids []string, folder string) error {
	if folder != "" && !hasFolder(folder) {
		return i18n.Error("文件夹「%s」不存在", folder)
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

// inFolder are the recordings of a folder and of the ones inside it.
func inFolder(path string) []string {
	rows, _ := DB.Q("SELECT id, folder FROM recordings WHERE folder!=''")
	ids := []string{}
	for _, r := range rows {
		if InFolder(r.S("folder"), path) {
			ids = append(ids, r.S("id"))
		}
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
