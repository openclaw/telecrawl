//go:build !windows

package store

import (
	"os"
	"path/filepath"
	"syscall"
)

func resolveArchivePath(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

func sharedMemoryHasSingleLink(_ string, info os.FileInfo) (bool, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1, nil
}
