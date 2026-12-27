package core

import (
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
		sd, err := windows.GetNamedSecurityInfo(SettingsPath(), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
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
}
