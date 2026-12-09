package folder

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRejectSymlinks(t *testing.T) {
	base := t.TempDir()
	input := filepath.Join(base, "input")
	if err := os.Mkdir(input, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(input, "link")); err != nil {
		t.Skipf("symlink creation is unavailable: %v", err)
	}
	if archive, err := Open(input); err == nil {
		archive.Close()
		t.Fatal("accepted a symlink")
	}
}
