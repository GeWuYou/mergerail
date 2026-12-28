//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

func syncOwnership(stateDir, parentDir, targetPath string) {
	candidates := []string{
		filepath.Join(stateDir, "status.json"),
		filepath.Join(parentDir, "mergerail.db"),
		parentDir,
	}
	for _, ref := range candidates {
		if ref == "" || ref == targetPath {
			continue
		}
		info, err := os.Stat(ref)
		if err != nil {
			continue
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			continue
		}
		_ = os.Chown(targetPath, int(st.Uid), int(st.Gid))
		return
	}
}
