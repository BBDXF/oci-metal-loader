package main

import (
	"io/fs"
	"path/filepath"
	"syscall"
)

// dirAllocated is the disk space (allocated blocks, so sparse files count what they really use) of everything below dirs.
func dirAllocated(dirs ...string) int64 {
	var n int64
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if fi, err := e.Info(); err == nil {
				if st, ok := fi.Sys().(*syscall.Stat_t); ok {
					n += st.Blocks * 512
				}
			}
			return nil
		})
	}
	return n
}
