package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

func Replace(path string, content []byte, mode fs.FileMode) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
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
