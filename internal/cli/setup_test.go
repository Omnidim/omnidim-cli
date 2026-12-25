package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Omnidim/omnidim-cli/internal/credentials"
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

func TestSetupSignsInWhenTheVariableHoldsAnOldKey(t *testing.T) {
	cases := map[string]struct {
		saved string
		typed string
		key   string
	}{
		"with a saved sign-in":          {saved: "saved-key-1234", key: "saved-key-1234"},
		"with no saved sign-in":         {typed: "new-key-5678\r", key: "new-key-5678"},
		"with an old saved sign-in too": {saved: "older-key-0000", typed: "new-key-5678\r", key: "new-key-5678"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			toolFolder(t)
			t.Setenv("OMNIDIM_API_KEY", "old-key-9999")
			if c.saved != "" {
				if _, err := credentials.Save(c.saved); err != nil {
					t.Fatal(err)
				}
			}
			r.answer = func(got received) (int, string) {
				if !strings.Contains(got.Key, c.key) {
					return 401, `{"error":"bad key"}`
				}
				return 200, `{"organization":{"name":"Acme"},"bots":[{"id":9,"name":"Front desk"}]}`
			}
			var shown bytes.Buffer
			code := Run(context.Background(), []string{"setup"}, Streams{
				In: io.MultiReader(strings.NewReader(c.typed), strings.NewReader("\n")), Out: &shown, Err: &shown, Interactive: true, RawInput: noRawInput,
			})
			if code != 0 || !strings.Contains(shown.String(), "Signed in to Acme") || !strings.Contains(shown.String(), "Later: omnidim call") {
				t.Fatalf("exit %d: %s", code, shown.String())
			}
			if !strings.Contains(shown.String(), "Remove the old key") {
				t.Errorf("did not say how to remove the old key: %s", shown.String())
			}
			if saved, _, _ := credentials.Saved(); saved.Value != c.key {
				t.Errorf("saved %q, want %q", saved.Value, c.key)
			}
		})
	}
}

func TestSetupSkipsAVariableThatCannotBeAKey(t *testing.T) {
	r := newRig(t)
	toolFolder(t)
	t.Setenv("OMNIDIM_API_KEY", "old-key-9999\nsecond line")
	if _, err := credentials.Save("saved-key-1234"); err != nil {
		t.Fatal(err)
	}
	r.person, r.input = true, "\n"
	r.answer = func(received) (int, string) {
		return 200, `{"organization":{"name":"Acme"},"bots":[{"id":9,"name":"Front desk"}]}`
	}
	if code, out, errs := r.run("setup"); code != 0 || !strings.Contains(out+errs, "Signed in to Acme") {
		t.Fatalf("exit %d: %s%s", code, out, errs)
	}
}

func TestSetupKeepsTheVariableWhenTheKeyWasNotRejected(t *testing.T) {
	for _, status := range []int{403, 500} {
		r := newRig(t)
		toolFolder(t)
		if _, err := credentials.Save("saved-key-1234"); err != nil {
			t.Fatal(err)
		}
		r.person = true
		r.answer = func(received) (int, string) { return status, `{"error":"no"}` }
		if code, _, errs := r.run("setup"); code == 0 || strings.Contains(errs, "skips it") {
			t.Errorf("%d: exit %d: %s", status, code, errs)
		}
		for _, request := range r.requests {
			if strings.Contains(request.Key, "saved-key-1234") {
				t.Errorf("%d: tried the saved key", status)
			}
		}
	}
}

func TestTheStepsToRemoveAnOldKeyFitTheComputer(t *testing.T) {
	for system, want := range map[string]string{"windows": "Remove-Item Env:OMNIDIM_API_KEY", "darwin": "unset OMNIDIM_API_KEY", "linux": "unset OMNIDIM_API_KEY"} {
		if command, _ := removeVariable(system); command != want {
			t.Errorf("%s: %s", system, command)
		}
	}
}

func TestSetupLeavesOutALogoTheInstallerAlreadyShowed(t *testing.T) {
	for shown, want := range map[string]bool{"": true, "1": false} {
		r := newRig(t)
		toolFolder(t)
		t.Setenv("OMNIDIM_LOGO_SHOWN", shown)
		r.person, r.input = true, "\n"
		r.answer = func(received) (int, string) { return 200, `{"organization":{"name":"Acme"},"bots":[{"id":9}]}` }
		if _, out, errs := r.run("setup"); strings.Contains(out+errs, "DIMENSION") != want {
			t.Errorf("OMNIDIM_LOGO_SHOWN=%q: %s%s", shown, out, errs)
		}
	}
}

func TestAddingShowsEachAgentAsItFinishes(t *testing.T) {
	for name, live := range map[string]bool{"at a terminal": true, "in a script": false} {
		t.Run(name, func(t *testing.T) {
			newRig(t)
			folder := toolFolder(t)
			fakeTool(t, folder, "codex", "exit 0")
			fakeTool(t, folder, "gemini", "sleep 1")
			fakeTool(t, folder, "grok", "echo no network >&2; exit 1")
			var shown bytes.Buffer
			typing := "untouched"
			streams := Streams{In: strings.NewReader(""), Out: io.Discard, Err: &shown}
			if live {
				streams.Interactive, streams.Width, streams.Colour = true, 80, true
				streams.HideTyping = func() func() {
					typing = "hidden"
					return func() { typing = "shown again" }
				}
			}
			Run(context.Background(), []string{"setup", "agent"}, streams)
			screen := shown.String()
			codex, gemini := strings.Index(screen, "✓ Codex"), strings.Index(screen, "✓ Gemini CLI")
			if live {
				screen = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]").ReplaceAllString(screen, "")
				codex, gemini = strings.Index(screen, "✓ Codex"), strings.Index(screen, "✓ Gemini CLI")
				if waiting := strings.Index(screen, "Gemini CLI"); waiting < 0 || waiting > codex {
					t.Errorf("did not show Gemini CLI while it was waiting: %s", screen)
				}
				if typing != "shown again" {
					t.Errorf("typing was %s", typing)
				}
				if moves := strings.Count(screen, "Gemini CLI"); moves < 6 {
					t.Errorf("redrew the waiting agent only %d times in a second", moves)
				}
			} else {
				if strings.Contains(screen, "\x1b") {
					t.Errorf("sent terminal codes to a script: %q", screen)
				}
				if !strings.HasPrefix(screen, "Adding it to ") {
					t.Errorf("stayed silent until the first agent finished: %s", screen)
				}
			}
			if codex < 0 || gemini < codex || !strings.Contains(screen, "✗ Grok Build") {
				t.Errorf("did not show each agent as it finished: %s", screen)
			}
		})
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

func serveSkills(t *testing.T, files map[string]string) *int {
	t.Helper()
	var packed bytes.Buffer
	zipped := gzip.NewWriter(&packed)
	archive := tar.NewWriter(zipped)
	for name, content := range files {
		if err := archive.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		_, _ = archive.Write([]byte(content))
	}
	_, _ = archive.Close(), zipped.Close()
	asked := new(int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*asked++
		_, _ = w.Write(packed.Bytes())
	}))
	before := skillsArchive
	skillsArchive = server.URL
	t.Cleanup(func() { skillsArchive = before; server.Close() })
	return asked
}

func TestAppsWithoutAPluginGetTheirOwnSkills(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	fakeTool(t, folder, "opencode", "true")
	home, _ := os.UserHomeDir()
	if err := os.MkdirAll(filepath.Join(home, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	asked := serveSkills(t, map[string]string{
		"skills-HEAD/skills/omnidim-connect/SKILL.md":     "connect",
		"skills-HEAD/skills/omnidim-x/../../../escape.md": "bad",
		"skills-HEAD/README.md":                           "readme",
	})
	code, _, errs := r.run("setup", "agent")
	for _, place := range []string{".cursor/skills", ".config/opencode/skills"} {
		if raw, _ := os.ReadFile(filepath.Join(home, place, "omnidim-connect", "SKILL.md")); string(raw) != "connect" {
			t.Errorf("%s has %q", place, raw)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "escape.md")); err == nil {
		t.Error("a file landed outside the skills folder")
	}
	if _, err := os.Stat(filepath.Join(home, ".agents")); err == nil {
		t.Error("the folder that Codex, Gemini and Grok also read was filled")
	}
	if code != 0 || *asked != 1 {
		t.Fatalf("exit %d, downloaded %d times: %s", code, *asked, errs)
	}
}

func TestSetupReportsSkillsItCouldNotAdd(t *testing.T) {
	r := newRig(t)
	toolFolder(t)
	serveSkills(t, nil)
	if code, _, errs := r.run("setup", "agent", "cursor"); code != 1 || !strings.Contains(errs, "skills") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}
