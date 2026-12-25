package credentials

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const EnvironmentVariable = "OMNIDIM_API_KEY"

type Source string

const (
	FromEnvironment Source = "the OMNIDIM_API_KEY variable"
	FromFile        Source = "the saved sign-in"
)

type Key struct {
	Value  string
	Source Source
}

func (k Key) Masked() string {
	if len(k.Value) < 12 {
		return "****"
	}
	return "****" + k.Value[len(k.Value)-4:]
}

func Path() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "omnidim", "credentials"), nil
}

func Environment() (Key, bool) {
	value := strings.TrimSpace(os.Getenv(EnvironmentVariable))
	return Key{Value: value, Source: FromEnvironment}, value != ""
}

func Saved() (Key, bool, error) {
	path, err := Path()
	if err != nil {
		return Key{}, false, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Key{}, false, nil
	}
	if err != nil {
		return Key{}, false, fmt.Errorf("read the saved sign-in: %w", err)
	}
	value := strings.TrimSpace(string(raw))
	return Key{Value: value, Source: FromFile}, value != "", nil
}

func Current() (Key, bool, error) {
	if key, ok := Environment(); ok {
		return key, true, nil
	}
	return Saved()
}

func Save(value string) (string, error) {
	path, err := Path()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".credentials-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.WriteString(value + "\n"); err != nil {
		temporary.Close()
		return "", err
	}
	if err := temporary.Close(); err != nil {
		return "", err
	}
	return path, os.Rename(temporary.Name(), path)
}

func Delete() (bool, error) {
	path, err := Path()
	if err != nil {
		return false, err
	}
	err = os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
