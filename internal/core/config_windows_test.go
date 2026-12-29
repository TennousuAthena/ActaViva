package core

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSaveSettingsRestrictsWindowsDACL(t *testing.T) {
	saved := Home
	t.Cleanup(func() { Home = saved })
	Home = t.TempDir()
	for range 2 {
		if err := SaveSettings(defaults()); err != nil {
			t.Fatal(err)
		}
		checkPrivateACL(t, SettingsPath())
		checkPrivateACL(t, SettingsPath()+".bak")
	}
}
func TestWindowsLiveMapACL(t *testing.T) {
	library(t)
	id, err := reserveRecording()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = InsertRec(F{"id": id}); err != nil {
		t.Fatal(err)
	}
	if err = SaveLiveOutline(id, []LiveBranch{{Title: "Fixture"}}); err != nil {
		t.Fatal(err)
	}
	checkPrivateACL(t, filepath.Join(RecDir(id), "live-map.json"))
}
func checkPrivateACL(t *testing.T, path string) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatalf("settings DACL is not protected: %#x, %v", control, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil || dacl.AceCount != 1 {
		t.Fatalf("settings DACL is not restricted to one account: %v, %v", dacl, err)
	}
}
