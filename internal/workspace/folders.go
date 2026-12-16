package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// folderLimit bounds a listing, so a huge folder stays quick to show.
const folderLimit = 500

// Folder is one folder in a listing.
type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Project is set for a Git repository.
	Project bool `json:"project"`
}

// FolderListing is the folders inside one folder, for choosing a project on
// a machine without a native folder dialog, such as one reached over SSH.
type FolderListing struct {
	Path string `json:"path"`
	// Parent is empty at the top of the file system.
	Parent  string   `json:"parent"`
	Home    string   `json:"home"`
	Folders []Folder `json:"folders"`
	// Truncated is set when only the first folderLimit folders are listed.
	Truncated bool `json:"truncated"`
}

// ListFolders lists the folders inside dir, or inside the home folder when
// dir is empty. Hidden folders are left out, and at most 500 are listed, by
// name.
func (a *Workspace) ListFolders(dir string) (FolderListing, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return FolderListing{}, err
	}
	if dir == "" {
		dir = home
	}
	if !filepath.IsAbs(dir) {
		return FolderListing{}, errors.New("choose a folder by its full path")
	}
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return FolderListing{}, err
	}
	listing := FolderListing{Path: dir, Home: home, Folders: []Folder{}}
	if parent := filepath.Dir(dir); parent != dir {
		listing.Parent = parent
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !entry.IsDir() {
			// A link to a folder counts as one.
			if entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			if info, err := os.Stat(filepath.Join(dir, name)); err != nil || !info.IsDir() {
				continue
			}
		}
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := strings.ToLower(names[i]), strings.ToLower(names[j])
		if a != b {
			return a < b
		}
		return names[i] < names[j]
	})
	if len(names) > folderLimit {
		names, listing.Truncated = names[:folderLimit], true
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		_, err := os.Stat(filepath.Join(path, ".git"))
		listing.Folders = append(listing.Folders, Folder{Name: name, Path: path, Project: err == nil})
	}
	return listing, nil
}

// AddProjectFolder records a folder chosen from ListFolders as a project and
// returns the project's path.
func (a *Workspace) AddProjectFolder(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", errors.New("choose a folder by its full path")
	}
	return AddProject(a, dir)
}
