package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type FileEntry struct {
	name     string
	path     string
	isDir    bool
	depth    int
	expanded bool
}

type FileTree struct {
	root     string
	entries  []FileEntry
	expanded map[string]bool
}

func NewFileTree(root string) *FileTree {
	ft := &FileTree{
		root:     root,
		expanded: make(map[string]bool),
	}
	ft.Refresh()
	return ft
}

func (ft *FileTree) Refresh() {
	ft.entries = nil
	ft.walk(ft.root, 0)
}

func (ft *FileTree) walk(dir string, depth int) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDir() != items[j].IsDir() {
			return items[i].IsDir()
		}
		ni, nj := strings.ToLower(items[i].Name()), strings.ToLower(items[j].Name())
		if ni != nj {
			return ni < nj
		}
		return items[i].Name() < items[j].Name()
	})
	for _, it := range items {
		name := it.Name()
		if len(name) > 0 && name[0] == '.' {
			continue
		}
		full := filepath.Join(dir, name)
		isDir := it.IsDir()
		exp := isDir && ft.expanded[full]
		ft.entries = append(ft.entries, FileEntry{
			name:     name,
			path:     full,
			isDir:    isDir,
			depth:    depth,
			expanded: exp,
		})
		if exp && depth < 11 {
			ft.walk(full, depth+1)
		}
	}
}

func (ft *FileTree) ToggleDir(path string) {
	ft.expanded[path] = !ft.expanded[path]
	ft.Refresh()
}
