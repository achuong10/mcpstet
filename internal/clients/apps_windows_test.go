package clients

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopFoldersOnWindows(t *testing.T) {
	c := newComputer(t)
	old := filepath.Join(c.home, "AppData", "Roaming", "Claude", desktopFile)
	packaged := filepath.Join(c.home, "AppData", "Local", "Packages", "Claude_x1", "LocalCache", "Roaming", "Claude", desktopFile)
	c.write(old, one("old"))
	c.finds(c.project, "Claude Desktop:old")

	// One file under two names, as a program sees it that the app starts.
	if err := os.MkdirAll(filepath.Dir(packaged), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(old, packaged); err != nil {
		t.Fatal(err)
	}
	if found := c.finds(c.project, "Claude Desktop:old"); found[0].File != old {
		t.Error(found[0].File)
	}

	if err := os.Remove(packaged); err != nil {
		t.Fatal(err)
	}
	c.write(packaged, one("packaged"))
	c.finds(c.project, "Claude Desktop:old", "Claude Desktop, packaged app:packaged")

	// The app moved its data and left both.
	c.write(c.desktop(), one("new"))
	c.finds(c.project, "Claude Desktop:new", "Claude Desktop, packaged app:old", "Claude Desktop, packaged app 2:packaged")
	c.write(filepath.Join(filepath.Dir(old), ".user-data-left.Claude_x1"), "")
	c.write(filepath.Join(filepath.Dir(packaged), ".user-data-left.Claude_x1"), "")
	c.finds(c.project, "Claude Desktop:new")
}
