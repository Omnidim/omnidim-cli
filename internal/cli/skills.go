package cli

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Omnidim/omnidim-cli/internal/files"
)

const largestArchive = 20 << 20

var skillsArchive = "https://codeload.github.com/" + skillsRepo + "/tar.gz/HEAD"

type skillFiles map[string][]byte

func downloadSkills(ctx context.Context) (skillFiles, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, skillsArchive, nil)
	if err != nil {
		return nil, err
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("download the skills: %w", err)
	}
	defer func() { _ = answer.Body.Close() }()
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download the skills: GitHub answered %s", answer.Status)
	}
	return readSkills(io.LimitReader(answer.Body, largestArchive))
}

func readSkills(archive io.Reader) (skillFiles, error) {
	unzipped, err := gzip.NewReader(archive)
	if err != nil {
		return nil, fmt.Errorf("read the skills: %w", err)
	}
	found := skillFiles{}
	entries := tar.NewReader(io.LimitReader(unzipped, largestArchive))
	for {
		entry, err := entries.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read the skills: %w", err)
		}
		_, inside, _ := strings.Cut(entry.Name, "/")
		name, isSkill := strings.CutPrefix(inside, "skills/")
		if entry.Typeflag != tar.TypeReg || !isSkill || !strings.HasPrefix(name, "omnidim-") || !filepath.IsLocal(filepath.FromSlash(name)) {
			continue
		}
		if found[name], err = io.ReadAll(entries); err != nil {
			return nil, fmt.Errorf("read the skills: %w", err)
		}
	}
	if len(found) == 0 {
		return nil, errors.New("read the skills: the download held none")
	}
	return found, nil
}

func (s skillFiles) writeTo(folder string) error {
	for name, content := range s {
		path := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := files.Replace(path, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}
