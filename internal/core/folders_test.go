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
	names := func() []string {
		out := []string{}
		for _, f := range Folders() {
			out = append(out, f.Name)
		}
		return out
	}
	if got := names(); !reflect.DeepEqual(got, []string{"第 2 讲", "第 10 讲", "客户"}) {
		t.Errorf("the folders are %q", got)
	}
	if _, err := AddFolder("客户"); err == nil {
		t.Error("two folders of one name")
	}
	if _, err := AddFolder("  "); err == nil {
		t.Error("a folder without a name")
	}
	if err := MoveToFolder([]string{id}, "没有"); err == nil {
		t.Error("moved into a folder that isn't there")
	}
	if err := MoveToFolder([]string{id}, "客户"); err != nil {
		t.Fatal(err)
	}
	if md := Markdown(id, false); !strings.Contains(md, "folder: \"客户\"\n") {
		t.Errorf("the export has no folder:\n%s", md)
	}
	if _, err := RenameFolder("客户", "第 2 讲"); err == nil {
		t.Error("renamed over another folder")
	}
	if _, err := RenameFolder("客户", "合作方"); err != nil || GetRec(id).Folder != "合作方" {
		t.Errorf("renamed, the recording is in %q (%v)", GetRec(id).Folder, err)
	}
	FileNew([]string{id}, "第 2 讲")
	if GetRec(id).Folder != "合作方" {
		t.Error("a filed recording was moved")
	}
	ids, err := DeleteFolder("合作方")
	if err != nil || !reflect.DeepEqual(ids, []string{id}) || GetRec(id) == nil || GetRec(id).Folder != "" {
		t.Errorf("deleting gives %v, %v", ids, err)
	}
	if err := RestoreFolder("合作方", ids); err != nil || GetRec(id).Folder != "合作方" {
		t.Errorf("restored, the recording is in %q (%v)", GetRec(id).Folder, err)
	}
	if md := Markdown(id, false); strings.Count(md, "folder:") != 1 {
		t.Error("the export has the folder twice")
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
