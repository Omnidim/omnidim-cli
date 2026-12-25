package script_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func install(t *testing.T, folder string, serve func(w http.ResponseWriter, name string, archive []byte)) (string, error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the script is for macOS and Linux")
	}
	program := []byte("#!/bin/sh\necho omnidim 9.9.9\n")
	var archive bytes.Buffer
	zipped := gzip.NewWriter(&archive)
	files := tar.NewWriter(zipped)
	if err := files.WriteHeader(&tar.Header{Name: "omnidim", Mode: 0o755, Size: int64(len(program))}); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Write(program); err != nil {
		t.Fatal(err)
	}
	if err := files.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serve(w, filepath.Base(r.URL.Path), archive.Bytes())
	}))
	t.Cleanup(server.Close)
	command := exec.CommandContext(t.Context(), "sh", "install.sh")
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "SHELL=/bin/zsh", "OMNIDIM_RELEASES_URL=" + server.URL, "OMNIDIM_INSTALL_DIR=" + folder}
	output, err := command.CombinedOutput()
	return string(output), err
}

func serveRelease(w http.ResponseWriter, name string, archive []byte) {
	if name != "checksums.txt" {
		_, _ = w.Write(archive)
		return
	}
	fmt.Fprintf(w, "%x  omnidim_%s_%s.tar.gz\n", sha256.Sum256(archive), runtime.GOOS, runtime.GOARCH)
}

func TestInstallsTheProgram(t *testing.T) {
	folder := t.TempDir()
	output, err := install(t, folder, serveRelease)
	if err != nil || !strings.Contains(output, "Installed omnidim 9.9.9") {
		t.Fatalf("%v: %s", err, output)
	}
	if version, err := exec.CommandContext(t.Context(), filepath.Join(folder, "omnidim")).Output(); err != nil || string(version) != "omnidim 9.9.9\n" {
		t.Fatalf("%v: %s", err, version)
	}
}

func TestInstallsNothingWhenTheDownloadIsBad(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter, name string, archive []byte){
		"missing": func(w http.ResponseWriter, _ string, _ []byte) { w.WriteHeader(http.StatusNotFound) },
		"changed": func(w http.ResponseWriter, name string, archive []byte) {
			if name != "checksums.txt" {
				archive = append([]byte("changed"), archive...)
				_, _ = w.Write(archive)
				return
			}
			serveRelease(w, name, archive)
		},
		"not listed": func(w http.ResponseWriter, name string, archive []byte) {
			if name != "checksums.txt" {
				serveRelease(w, name, archive)
			}
		},
	}
	for name, serve := range cases {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			output, err := install(t, folder, serve)
			if err == nil || !strings.Contains(output, "Error: ") {
				t.Errorf("%v: %s", err, output)
			}
			if left, _ := os.ReadDir(folder); len(left) != 0 {
				t.Errorf("left %v", left)
			}
		})
	}
}

func TestShowsNoCommandForAFolderTheShellWouldMisread(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "o'brien$x")
	output, err := install(t, folder, serveRelease)
	if err != nil || !strings.Contains(output, "Add this folder to your PATH: "+folder) || strings.Contains(output, "export PATH") {
		t.Fatalf("%v: %s", err, output)
	}
}
