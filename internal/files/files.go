package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const mostLinks = 40

func followLinks(path string) (string, error) {
	for range mostLinks {
		if info, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) || (err == nil && info.Mode()&fs.ModeSymlink == 0) {
			return path, nil
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		path = target
	}
	return "", errors.New(path + " links to itself")
}

func Replace(path string, content []byte, mode fs.FileMode) error {
	path, err := followLinks(path)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".omnidim-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temporary.Name()) }()
	_, writeErr := temporary.Write(content)
	if err := errors.Join(writeErr, temporary.Close(), os.Chmod(temporary.Name(), mode)); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}
