package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestFolders(t *testing.T) {
	id := meeting(t)
	for _, n := range []string{" 第 10 讲 ", "第 2 讲", "客户"} {
		if _, err := AddFolder(n); err != nil {
			t.Fatal(err)
		}
	}
	paths := func() []string {
		out := []string{}
		for _, f := range Folders() {
			out = append(out, f.Path)
		}
		return out
	}
	want := func(ps ...string) {
		t.Helper()
		if got := paths(); !reflect.DeepEqual(got, ps) {
			t.Errorf("the folders are %q, not %q", got, ps)
		}
	}
	want("第 2 讲", "第 10 讲", "客户")
	for _, bad := range []string{"客户", "  ", "a/b/c", "客户/", strings.Repeat("长", maxFolderName+1)} {
		if _, err := AddFolder(bad); err == nil {
			t.Errorf("a folder of the name %q", bad)
		}
	}
	// One inside another: after it in the list, and counted in it.
	if p, err := NewFolder("客户", "甲方"); err != nil || p != "客户/甲方" {
		t.Fatalf("a folder inside gives %q, %v", p, err)
	}
	if _, err := NewFolder("客户/甲方", "更深"); err != errDeepFolder {
		t.Errorf("a third level gives %v", err)
	}
	if _, err := NewFolder("客户", "a/b"); err == nil {
		t.Error("a name with a slash")
	}
	if _, err := NewFolder("没有", "a"); err == nil {
		t.Error("a folder in one that isn't there")
	}
	if p, err := AddFolder("学校/数学"); err != nil || p != "学校/数学" { // makes 学校 too
		t.Errorf("a path gives %q, %v", p, err)
	}
	want("第 2 讲", "第 10 讲", "客户", "客户/甲方", "学校", "学校/数学")
	if err := MoveToFolder([]string{id}, "没有"); err == nil {
		t.Error("moved into a folder that isn't there")
	}
	if err := MoveToFolder([]string{id}, "客户/甲方"); err != nil {
		t.Fatal(err)
	}
	count := func(path string) int {
		for _, f := range Folders() {
			if f.Path == path {
				return f.Count
			}
		}
		return -1
	}
	if count("客户") != 1 || count("客户/甲方") != 1 || count("学校") != 0 || !reflect.DeepEqual(inFolder("客户"), []string{id}) {
		t.Errorf("the counts are %v", Folders())
	}
	if md := Markdown(id, false); strings.Count(md, "folder: \"客户/甲方\"\n") != 1 {
		t.Errorf("the export has no folder:\n%s", md)
	}
	// Renaming a folder takes the ones inside along.
	if _, err := RenameFolder("客户", "学校"); err == nil {
		t.Error("renamed over another folder")
	}
	if p, err := RenameFolder("客户", "合作方"); err != nil || p != "合作方" || GetRec(id).Folder != "合作方/甲方" {
		t.Errorf("renamed, the recording is in %q (%v)", GetRec(id).Folder, err)
	}
	if p, err := RenameFolder("合作方/甲方", "乙方"); err != nil || p != "合作方/乙方" || GetRec(id).Folder != p {
		t.Errorf("renamed inside, it is in %q (%v)", GetRec(id).Folder, err)
	}
	// Moving one: into another, out again, never deeper than two.
	if _, err := MoveFolder("合作方", "学校/合作方"); err != errDeepFolder {
		t.Errorf("a folder with folders in it moves into another: %v", err)
	}
	if _, err := MoveFolder("学校", "学校/学校"); err == nil {
		t.Error("a folder moves into itself")
	}
	if p, err := MoveFolder("合作方/乙方", "乙方"); err != nil || GetRec(id).Folder != p {
		t.Errorf("moved out, it is in %q (%v)", GetRec(id).Folder, err)
	}
	if p, err := MoveFolder("乙方", "合作方/乙方"); err != nil || GetRec(id).Folder != p {
		t.Errorf("moved back, it is in %q (%v)", GetRec(id).Folder, err)
	}
	FileNew([]string{id}, "第 2 讲")
	if GetRec(id).Folder != "合作方/乙方" {
		t.Error("a filed recording was moved")
	}
	// Taking away: the inner one leaves its recordings in the outer one.
	gone, err := DeleteFolder("合作方/乙方")
	if err != nil || GetRec(id).Folder != "合作方" {
		t.Errorf("deleting the inner one leaves it in %q (%v)", GetRec(id).Folder, err)
	}
	if err := RestoreFolder(gone); err != nil || GetRec(id).Folder != "合作方/乙方" {
		t.Errorf("restored, it is in %q (%v)", GetRec(id).Folder, err)
	}
	gone, err = DeleteFolder("合作方")
	if err != nil || len(gone.Paths) != 2 || GetRec(id) == nil || GetRec(id).Folder != "" {
		t.Errorf("deleting the outer one gives %v, %v", gone, err)
	}
	want("第 2 讲", "第 10 讲", "学校", "学校/数学")
	if err := RestoreFolder(gone); err != nil || GetRec(id).Folder != "合作方/乙方" || count("合作方") != 1 {
		t.Errorf("restored, it is in %q (%v)", GetRec(id).Folder, err)
	}
}

// A library from before folders inside folders, where a name could hold "/".
func TestFolderNamesWithSlash(t *testing.T) {
	id := meeting(t)
	_, _ = DB.X("INSERT INTO folders(name, created_at) VALUES('2026/上半年','')")
	_, _ = DB.X("UPDATE recordings SET folder='2026/上半年' WHERE id=?", id)
	_, _ = DB.X("PRAGMA user_version=4")
	if err := DB.migrate(); err != nil {
		t.Fatal(err)
	}
	if f := Folders(); len(f) != 1 || f[0].Path != "2026／上半年" || f[0].Count != 1 || GetRec(id).Folder != f[0].Path {
		t.Errorf("the folders are %v, the recording in %q", f, GetRec(id).Folder)
	}
}

// What one process changes, another hears of once.
func TestTouched(t *testing.T) {
	library(t)
	Touch("a")
	Touch("a")
	Touch("")
	if got := TakeTouched(); len(got) != 2 {
		t.Errorf("heard of %q", got)
	}
	if got := TakeTouched(); len(got) != 0 {
		t.Errorf("heard again of %q", got)
	}
}
