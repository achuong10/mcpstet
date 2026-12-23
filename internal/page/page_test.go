package page

import (
	"io/fs"
	"regexp"
	"testing"
)

// The texts are from strangers, so nothing may read them as HTML or as code.
func TestTextsStayText(t *testing.T) {
	unsafe := regexp.MustCompile(`(?i)innerHTML|outerHTML|insertAdjacentHTML|setHTML|document\.write|DOMParser|createContextualFragment|srcdoc|\beval\(|new Function|https?://`)
	n := 0
	err := fs.WalkDir(Files, "files", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := Files.ReadFile(path)
		n++
		if found := unsafe.Find(b); found != nil {
			t.Errorf("%s has %s", path, found)
		}
		return err
	})
	if err != nil || n != 2 {
		t.Error(n, err)
	}
}
