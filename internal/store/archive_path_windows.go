package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func resolveArchivePath(path string) (string, error) {
	return resolveWindowsArchivePath(path, 0)
}

func sharedMemoryHasSingleLink(path string, info os.FileInfo) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return false, err
	}
	if !os.SameFile(info, opened) {
		return false, nil
	}
	var stat syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &stat); err != nil {
		return false, err
	}
	return stat.NumberOfLinks == 1, nil
}

// EvalSymlinks does not follow junctions. Resolve selected archive aliases one
// component at a time so junctions are followed before any parent traversal.
// Media confinement deliberately uses its separate, link-rejecting checks.
func resolveWindowsArchivePath(path string, links int) (string, error) {
	if links > 255 {
		return "", errors.New("archive path contains too many links")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("archive path must be fully qualified")
	}
	volume := filepath.VolumeName(path)
	resolved := volume + string(filepath.Separator)
	parts := strings.FieldsFunc(path[len(volume):], func(r rune) bool { return r == '/' || r == '\\' })
	for i, part := range parts {
		switch part {
		case ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}
		resolved = filepath.Join(resolved, part)
		info, err := os.Lstat(resolved)
		if err != nil {
			return "", err
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			target, err := os.Readlink(resolved)
			if err != nil {
				return "", err
			}
			if !filepath.IsAbs(target) {
				if filepath.VolumeName(target) != "" {
					return "", errors.New("archive link target must be fully qualified or relative")
				}
				if len(target) > 0 && os.IsPathSeparator(target[0]) {
					target = volume + target
				} else {
					target = filepath.Dir(resolved) + string(filepath.Separator) + target
				}
			}
			return resolveWindowsArchivePath(target+string(filepath.Separator)+strings.Join(parts[i+1:], string(filepath.Separator)), links+1)
		}
		if i < len(parts)-1 && !info.IsDir() {
			return "", &os.PathError{Op: "resolve archive", Path: resolved, Err: syscall.ENOTDIR}
		}
	}
	return filepath.EvalSymlinks(resolved)
}
