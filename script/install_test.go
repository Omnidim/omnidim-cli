package script_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/creack/pty"
)

func installer(t *testing.T, folder string, serve func(w http.ResponseWriter, name string, archive []byte), settings ...string) *exec.Cmd {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the script is for macOS and Linux")
	}
	program := []byte("#!/bin/sh\nif [ \"$1\" = setup ]; then echo asked for the key; exit ${SETUP_EXIT:-0}; fi\necho omnidim 9.9.9\n")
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
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "sh", "-c", string(script))
	command.Env = append([]string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "SHELL=/bin/zsh", "OMNIDIM_RELEASES_URL=" + server.URL, "OMNIDIM_INSTALL_DIR=" + folder}, settings...)
	return command
}

func install(t *testing.T, folder string, serve func(w http.ResponseWriter, name string, archive []byte)) (string, error) {
	t.Helper()
	output, err := installer(t, folder, serve).CombinedOutput()
	return string(output), err
}

func installAtATerminal(t *testing.T, folder string, settings ...string) string {
	t.Helper()
	command := installer(t, folder, serveRelease, append([]string{"TERM=xterm", "LANG=C"}, settings...)...)
	terminal, err := pty.StartWithSize(command, &pty.Winsize{Rows: 30, Cols: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	var shown bytes.Buffer
	_, _ = io.Copy(&shown, terminal)
	if err := command.Wait(); err != nil {
		t.Fatalf("%v: %s", err, shown.String())
	}
	return shown.String()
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

func home(t *testing.T, signedIn bool) string {
	t.Helper()
	folder := t.TempDir()
	if signedIn {
		if err := os.MkdirAll(filepath.Join(folder, ".config", "omnidim"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, ".config", "omnidim", "credentials"), []byte("key"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

func TestSetupStartsOnlyWhenAPersonNeedsIt(t *testing.T) {
	cases := map[string]struct {
		installed bool
		signedIn  bool
		settings  []string
		asks      bool
	}{
		"a new user":                    {asks: true},
		"a new user with another tool":  {signedIn: true, asks: true},
		"an upgrade with no sign-in":    {installed: true, asks: true},
		"an upgrade with a sign-in":     {installed: true, signedIn: true},
		"an upgrade with a key set":     {installed: true, settings: []string{"OMNIDIM_API_KEY=key"}},
		"continuous integration":        {settings: []string{"CI=true"}},
		"sudo":                          {settings: []string{"SUDO_USER=someone"}},
		"a person who turned setup off": {settings: []string{"OMNIDIM_NO_SETUP=1"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			if c.installed {
				if err := os.WriteFile(filepath.Join(folder, "omnidim"), []byte("#!/bin/sh\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			shown := installAtATerminal(t, folder, append(c.settings, "HOME="+home(t, c.signedIn))...)
			if asked := strings.Contains(shown, "asked for the key"); asked != c.asks {
				t.Errorf("setup started: %v, want %v: %s", asked, c.asks, shown)
			}
		})
	}
}

func TestAStoppedSetupNamesTheNextStepOnlyWhileSignedOut(t *testing.T) {
	for _, signedIn := range []bool{false, true} {
		shown := installAtATerminal(t, t.TempDir(), "SETUP_EXIT=130", "HOME="+home(t, signedIn))
		if named := strings.Contains(shown, "Next: omnidim setup"); named == signedIn {
			t.Errorf("signed in %v: %s", signedIn, shown)
		}
	}
}
