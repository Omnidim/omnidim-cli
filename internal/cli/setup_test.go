package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func fakeTool(t *testing.T, folder, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(folder, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func toolFolder(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in tools are shell scripts")
	}
	folder := t.TempDir()
	t.Setenv("PATH", folder+":/usr/bin:/bin")
	return folder
}

func TestSetupAddsEveryAgentItFindsAndReportsTheOneThatFails(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	record := filepath.Join(folder, "ran")
	fakeTool(t, folder, "codex", `echo "codex $*" >> `+record)
	fakeTool(t, folder, "gemini", "echo no network; exit 1")
	code, out, errs := r.run("setup", "agent", "--json")
	ran, _ := os.ReadFile(record)
	if string(ran) != "codex plugin marketplace add Omnidim/skills\ncodex plugin add omnidim@omnidim\n" {
		t.Fatalf("ran %q", ran)
	}
	if code != 1 || !strings.Contains(out, `"codex": "added"`) || !strings.Contains(errs, "no network") {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
}

func TestSetupWalksANewUserToAFirstCall(t *testing.T) {
	r := newRig(t)
	toolFolder(t)
	t.Setenv("OMNIDIM_API_KEY", "")
	r.person = true
	r.input = "\n"
	r.answer = func(received) (int, string) {
		return 200, `{"organization":{"name":"Acme"},"bots":[{"id":9,"name":"Front desk"}]}`
	}
	var errs bytes.Buffer
	code := Run(context.Background(), []string{"setup"}, Streams{
		In: io.MultiReader(strings.NewReader("new-key-5678\r"), strings.NewReader("\n")), Out: &errs, Err: &errs, Interactive: true,
		RawInput: noRawInput,
	})
	if code != 0 || !strings.Contains(errs.String(), "Signed in to Acme") || !strings.Contains(errs.String(), "Later: omnidim call") {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	for _, request := range r.requests {
		if request.Method != "GET" {
			t.Fatalf("setup sent %+v without being asked", request)
		}
	}
}

func TestTheFirstScreenNeverReachesAScript(t *testing.T) {
	r := newRig(t)
	_, out, errs := r.run()
	if strings.Contains(out+errs, "⣿") || strings.Contains(out+errs, "\x1b") || !strings.Contains(out, "Usage:") {
		t.Fatalf("printed %q %q", out, errs)
	}
}

func TestTheLogoFitsTheTerminal(t *testing.T) {
	for width, drawn := range map[int]bool{79: false, 80: true} {
		var shown bytes.Buffer
		a := &app{Streams: Streams{Err: &shown, Width: width, Colour: true}}
		a.printLogo()
		if strings.Contains(shown.String(), "⣿") != drawn {
			t.Errorf("width %d: %q", width, shown.String())
		}
	}
	for line := range strings.Lines(logo) {
		plain := strings.NewReplacer("{", "", "}", "", "\n", "").Replace(line)
		if utf8.RuneCountInString(plain)+2 > logoWidth {
			t.Errorf("too wide: %q", plain)
		}
	}
}

func TestSetupCanRunTwice(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	record := filepath.Join(folder, "ran")
	fakeTool(t, folder, "hermes", `echo "$*" >> `+record+`; if [ "$2" = install ]; then echo "Error: Plugin 'omnidim' already exists."; exit 1; fi`)
	code, out, errs := r.run("setup", "agent", "--json")
	if code != 0 || !strings.Contains(out, "already there") {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	if ran, _ := os.ReadFile(record); !strings.Contains(string(ran), "plugins enable omnidim") {
		t.Fatalf("an installed plugin was left switched off: %q", ran)
	}
}

func TestSetupLeavesAnExistingOpenCodeServerAlone(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	record := filepath.Join(folder, "ran")
	fakeTool(t, folder, "opencode", "echo ran >> "+record)
	home, _ := os.UserHomeDir()
	config := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "opencode.jsonc"), []byte(`{"mcp":{"omnidim":{"url":"mine"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := r.run("setup", "agent", "opencode", "--json")
	if _, err := os.Stat(record); code != 0 || err == nil || !strings.Contains(out, "already there") {
		t.Fatalf("exit %d, ran it: %v, %s", code, err == nil, out)
	}
}

func TestAppsWithoutAPluginGetTheSharedSkillsOnce(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	record := filepath.Join(folder, "ran")
	fakeTool(t, folder, "npx", `echo "$*" >> `+record)
	fakeTool(t, folder, "opencode", "true")
	home, _ := os.UserHomeDir()
	if err := os.MkdirAll(filepath.Join(home, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, errs := r.run("setup", "agent", "--json")
	ran, _ := os.ReadFile(record)
	if code != 0 || string(ran) != "-y skills add Omnidim/skills --skill * -a universal -g -y\n" || !strings.Contains(out, `"skills": "added"`) {
		t.Fatalf("exit %d, ran %q: %s %s", code, ran, out, errs)
	}
}

func TestAnAppWithItsOwnPluginDoesNotFillTheSharedFolder(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	fakeTool(t, folder, "npx", "exit 1")
	fakeTool(t, folder, "codex", "true")
	if code, out, errs := r.run("setup", "agent", "--json"); code != 0 || strings.Contains(out, "skills") {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
}

func TestSetupSaysWhenSkillsNeedNode(t *testing.T) {
	r := newRig(t)
	toolFolder(t)
	t.Setenv("PATH", t.TempDir())
	home, _ := os.UserHomeDir()
	if err := os.MkdirAll(filepath.Join(home, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := r.run("setup", "agent", "cursor"); code != 0 || !strings.Contains(errs, "Node.js") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}
