package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestListFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{"b-app/.git", "A-notes", ".hidden", "c"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(home, "file.txt"), nil, 0o600)
	_ = os.Symlink(filepath.Join(home, "c"), filepath.Join(home, "linked"))
	_ = os.Symlink(filepath.Join(home, "file.txt"), filepath.Join(home, "linked-file"))
	a := &Workspace{}
	listing, err := a.ListFolders("")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range listing.Folders {
		names = append(names, fmt.Sprintf("%s:%v", f.Name, f.Project))
	}
	if fmt.Sprint(names) != "[A-notes:false b-app:true c:false linked:false]" || listing.Path != home || listing.Home != home || listing.Parent != filepath.Dir(home) || listing.Truncated {
		t.Fatalf("listing: %+v", listing)
	}
	if _, err := a.ListFolders("relative/path"); err == nil {
		t.Fatal("a relative path was listed")
	}
	if _, err := a.ListFolders(filepath.Join(home, "missing")); err == nil {
		t.Fatal("a missing folder was listed")
	}
	if root, err := a.ListFolders("/"); err != nil || root.Parent != "" {
		t.Fatalf("root: %+v %v", root.Parent, err)
	}
	// A huge folder is bounded.
	big := filepath.Join(home, "big")
	for i := range folderLimit + 5 {
		if err := os.MkdirAll(filepath.Join(big, fmt.Sprintf("d%04d", i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	listing, err = a.ListFolders(big)
	if err != nil || len(listing.Folders) != folderLimit || !listing.Truncated {
		t.Fatalf("big: %d %v %v", len(listing.Folders), listing.Truncated, err)
	}
	if _, err := a.AddProjectFolder("relative"); err == nil {
		t.Fatal("a relative project was added")
	}
}
