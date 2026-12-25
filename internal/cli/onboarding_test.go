package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (r *rig) answerPrompts(args []string, answers ...string) (int, string) {
	r.t.Helper()
	var readers []io.Reader
	for _, answer := range answers {
		readers = append(readers, strings.NewReader(answer))
	}
	var shown bytes.Buffer
	code := Run(context.Background(), args, Streams{
		In: io.MultiReader(readers...), Out: &shown, Err: &shown, Interactive: true, RawInput: noRawInput,
	})
	return code, shown.String()
}

func (r *rig) posts() (sent []received) {
	for _, request := range r.requests {
		if request.Method == "POST" {
			sent = append(sent, request)
		}
	}
	return sent
}

func accountWith(bots string) func(received) (int, string) {
	return func(got received) (int, string) {
		if got.Method == "POST" {
			return 200, `{"requestId":55}`
		}
		return 200, `{"organization":{"name":"Acme"},"bots":` + bots + `,"call_log_data":[{"id":2,"call_request_id":{"id":55},"call_status":"completed"}]}`
	}
}

func TestSetupCallsOnlyARealNumber(t *testing.T) {
	r := newRig(t)
	toolFolder(t)
	r.answer = accountWith(`[{"id":9,"name":"Front desk"}]`)
	code, shown := r.answerPrompts([]string{"setup"}, "no\n", "+1 555 123 4567\n", "9\n")
	sent := r.posts()
	if code != 0 || len(sent) != 1 || !strings.Contains(sent[0].Body, `"+15551234567"`) {
		t.Fatalf("exit %d, sent %+v: %s", code, sent, shown)
	}
}

func TestSetupDoesNotAskForANumberWithNoAgentToCall(t *testing.T) {
	r := newRig(t)
	toolFolder(t)
	r.answer = accountWith(`[]`)
	code, shown := r.answerPrompts([]string{"setup"})
	if code != 0 || strings.Contains(shown, "Your number") || !strings.Contains(shown, "no agents yet") {
		t.Fatalf("exit %d: %s", code, shown)
	}
}

func TestSetupInstallsNothingAfterNo(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	record := filepath.Join(folder, "ran")
	fakeTool(t, folder, "codex", "echo ran >> "+record)
	r.answer = accountWith(`[]`)
	code, shown := r.answerPrompts([]string{"setup"}, "n\n")
	if _, err := os.Stat(record); code != 0 || err == nil {
		t.Fatalf("exit %d, installed %v: %s", code, err == nil, shown)
	}
}

func TestSetupRefusesADryRun(t *testing.T) {
	r := newRig(t)
	code, shown := r.answerPrompts([]string{"setup", "--dry-run"}, "new-key-5678\r")
	r.wantRequests(0)
	if code != 3 || !strings.Contains(shown, "omnidim setup agent --dry-run") {
		t.Fatalf("exit %d: %s", code, shown)
	}
}

func TestAnEmptyPipeIsAMissingKeyNotAStop(t *testing.T) {
	r := newRig(t)
	code, _, errs := r.run("login")
	if code != 3 || !strings.Contains(errs, "no API key given") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestLoginGivesUpAfterThreeWrongKeys(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) { return 401, `{"error":"bad key"}` }
	code, _ := r.answerPrompts([]string{"login"}, "one\r", "two\r", "three\r", "four\r")
	r.wantRequests(3)
	if code != 2 {
		t.Fatalf("exit %d", code)
	}
}

func TestTheTerminalIsRestoredAndTheKeyNeverShown(t *testing.T) {
	r := newRig(t)
	r.answer = accountWith(`[]`)
	key := "abcdSECRETSECRETSECRETwxyz"
	for name, end := range map[string]string{"Enter": "\r", "Ctrl+C": "\x03"} {
		var readers []io.Reader
		for _, char := range key + end {
			readers = append(readers, strings.NewReader(string(char)))
		}
		restored := 0
		var shown bytes.Buffer
		Run(context.Background(), []string{"login"}, Streams{
			In: io.MultiReader(readers...), Out: &shown, Err: &shown, Interactive: true,
			RawInput: func() (func(), error) { return func() { restored++ }, nil },
		})
		typed := shown.String()[strings.Index(shown.String(), "API key: ")+len("API key: "):]
		typed, _, _ = strings.Cut(typed, "\n")
		if restored != 1 || strings.ContainsAny(typed, "SECRT") {
			t.Errorf("%s: restored %d times, showed %q", name, restored, typed)
		}
	}
}

func TestTheLogoNeedsAPersonAtAWideTerminal(t *testing.T) {
	newRig(t)
	for name, streams := range map[string]Streams{
		"output is a pipe": {Interactive: true, Colour: true},
		"input is a pipe":  {Width: 100, Colour: true},
	} {
		var shown bytes.Buffer
		streams.In, streams.Out, streams.Err = strings.NewReader(""), &shown, &shown
		Run(context.Background(), nil, streams)
		if strings.Contains(shown.String(), "\x1b") || !strings.Contains(shown.String(), "Usage:") {
			t.Errorf("%s: %q", name, shown.String())
		}
	}
}

func TestEachAppGetsTheConfigItReads(t *testing.T) {
	newRig(t)
	home, _ := os.UserHomeDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AppData", filepath.Join(home, "AppData"))
	want := map[string]string{
		"cursor":   `{"mcpServers":{"omnidim":{"url":"https://mcp.omnidim.io/mcp"}}}`,
		"windsurf": `{"mcpServers":{"omnidim":{"serverUrl":"https://mcp.omnidim.io/mcp"}}}`,
		"vscode":   `{"servers":{"omnidim":{"type":"http","url":"https://mcp.omnidim.io/mcp"}}}`,
	}
	for _, agent := range codingAgents() {
		if want[agent.id] == "" {
			continue
		}
		if err := agent.install(context.Background()); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(agent.config.path)
		var compact bytes.Buffer
		if err := json.Compact(&compact, raw); err != nil || compact.String() != want[agent.id] {
			t.Errorf("%s: %s", agent.id, raw)
		}
	}
}

func TestClaudeCodeGetsOurPlugin(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	record := filepath.Join(folder, "ran")
	fakeTool(t, folder, "claude", `echo "$*" >> `+record)
	r.run("setup", "agent", "claude")
	if ran, _ := os.ReadFile(record); string(ran) != "plugin marketplace add Omnidim/skills\nplugin install omnidim@omnidim\n" {
		t.Fatalf("ran %q", ran)
	}
}

func TestOpenCodeIsCheckedWhereItKeepsItsSettings(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	record := filepath.Join(folder, "ran")
	fakeTool(t, folder, "opencode", "pwd -P >> "+record)
	settings, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", settings)
	config := filepath.Join(settings, "opencode")
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(config, "opencode.jsonc")
	if err := os.WriteFile(file, []byte(`{"plugin":["omnidim"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run("setup", "agent", "opencode")
	if ran, _ := os.ReadFile(record); strings.TrimSpace(string(ran)) != config {
		t.Fatalf("ran in %q, want %q", ran, config)
	}
	if err := os.WriteFile(file, []byte(`{"mcp":{"omnidim": {"url":"mine"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := r.run("setup", "agent", "opencode", "--json"); !strings.Contains(out, "already there") {
		t.Fatal(out)
	}
}

func TestALinkedConfigStaysALink(t *testing.T) {
	folder := t.TempDir()
	real, link := filepath.Join(folder, "real.json"), filepath.Join(folder, "mcp.json")
	if err := os.WriteFile(real, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip("this system cannot make links")
	}
	if err := cursorAt(link).add(); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Lstat(link)
	if raw, _ := os.ReadFile(real); info.Mode()&os.ModeSymlink == 0 || !strings.Contains(string(raw), "omnidim") {
		t.Fatalf("link %v, file %s", info.Mode(), raw)
	}
}

func TestAnInstallThatHangsIsStopped(t *testing.T) {
	r := newRig(t)
	folder := toolFolder(t)
	survivor := filepath.Join(folder, "survived")
	fakeTool(t, folder, "codex", "(sleep 1; touch "+survivor+") & wait")
	before := installLimit
	installLimit = 200 * time.Millisecond
	t.Cleanup(func() { installLimit = before })
	began := time.Now()
	code, _, errs := r.run("setup", "agent", "codex")
	if code != 1 || !strings.Contains(errs, "took longer") || time.Since(began) > 10*time.Second {
		t.Fatalf("exit %d after %s: %s", code, time.Since(began), errs)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(survivor); err == nil {
		t.Fatal("the install went on after setup gave up")
	}
}

func TestALinkToAMissingConfigStaysALink(t *testing.T) {
	folder := t.TempDir()
	link := filepath.Join(folder, "mcp.json")
	if err := os.Symlink(filepath.Join("dotfiles", "mcp.json"), link); err != nil {
		t.Skip("this system cannot make links")
	}
	if err := cursorAt(link).add(); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Lstat(link)
	if raw, _ := os.ReadFile(filepath.Join(folder, "dotfiles", "mcp.json")); info.Mode()&os.ModeSymlink == 0 || !strings.Contains(string(raw), "omnidim") {
		t.Fatalf("link %v, file %s", info.Mode(), raw)
	}
}

func TestACallShowsHowLongItLasted(t *testing.T) {
	for seconds, want := range map[string]string{"18.0": "completed, 0:18\n", "87": "completed, 1:27\n", "60": "completed, 1:00\n", "null": "completed\n"} {
		r := newRig(t)
		r.answer = func(got received) (int, string) {
			if got.Method == "POST" {
				return 200, `{"requestId":55}`
			}
			return 200, `{"call_log_data":[{"id":2,"call_request_id":{"id":55},"call_status":"completed","call_duration":"0.00:18.00","total_call_duration_seconds":` + seconds + `}]}`
		}
		if _, out, _ := r.run("call", "+15551234567", "--agent-id", "9"); !strings.Contains(out, want) {
			t.Errorf("%s seconds: %q", seconds, out)
		}
	}
}
