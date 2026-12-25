package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Omnidim/omnidim-cli/internal/catalog"
)

type received struct {
	Method, URL, Body, Key string
	Header                 http.Header
}

type rig struct {
	t        *testing.T
	requests []received
	answer   func(received) (int, string)
	input    string
	person   bool
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, answer: func(received) (int, string) { return 200, `{}` }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		got := received{request.Method, request.URL.String(), string(body), strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer "), request.Header}
		r.requests = append(r.requests, got)
		status, answer := r.answer(got)
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("AppData", filepath.Join(home, "AppData"))
	t.Setenv("OMNIDIM_BASE_URL", server.URL)
	t.Setenv("OMNIDIM_API_KEY", "test-key-1234")
	serveSkills(t, map[string]string{"skills-HEAD/skills/omnidim-connect/SKILL.md": "connect"})
	return r
}

func noRawInput() (func(), error) { return func() {}, nil }

func (r *rig) run(args ...string) (code int, out, errs string) {
	r.t.Helper()
	var stdout, stderr bytes.Buffer
	code = Run(context.Background(), args, Streams{
		In: strings.NewReader(r.input), Out: &stdout, Err: &stderr, Interactive: r.person,
		RawInput: noRawInput,
	})
	return code, stdout.String(), stderr.String()
}

func (r *rig) wantRequests(count int) {
	r.t.Helper()
	if len(r.requests) != count {
		r.t.Fatalf("sent %d requests, want %d: %+v", len(r.requests), count, r.requests)
	}
}

func TestEveryOperationIsACommand(t *testing.T) {
	loaded, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	root, err := (&app{}).root()
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range loaded.Operations {
		found, rest, err := root.Find(strings.Fields(op.Command))
		if err != nil || len(rest) != 0 || !strings.HasSuffix(op.Command, " "+found.Name()) {
			t.Errorf("%s has no command %q", op.ID, op.Command)
		}
	}
}

func TestDeleteInAScriptNeedsYes(t *testing.T) {
	r := newRig(t)
	if code, _, _ := r.run("agents", "delete", "7"); code != 4 {
		t.Fatalf("exit %d, want 4", code)
	}
	r.wantRequests(0)
	if code, _, errs := r.run("agents", "delete", "7", "-y"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	r.wantRequests(1)
	if r.requests[0].Method != "DELETE" || r.requests[0].URL != "/agents/7" {
		t.Fatalf("sent %+v", r.requests[0])
	}
}

func TestDeleteAsksAPerson(t *testing.T) {
	for answer, sent := range map[string]int{"n\n": 0, "\n": 0, "y\n": 1} {
		r := newRig(t)
		r.person, r.input = true, answer
		r.run("agents", "delete", "7")
		r.wantRequests(sent)
	}
}

func TestACallIsPlacedOnceAndShowsItsTranscript(t *testing.T) {
	pollEvery = time.Millisecond
	r := newRig(t)
	polls := 0
	r.answer = func(got received) (int, string) {
		if got.Method == "POST" {
			return 200, `{"success":true,"requestId":55}`
		}
		polls++
		if polls == 1 {
			return 200, `{"call_log_data":[{"id":1,"call_request_id":{"id":54},"call_status":"completed","call_conversation":"someone else"}]}`
		}
		return 200, `{"call_log_data":[{"id":2,"call_request_id":{"id":55},"call_status":"completed","call_duration":"0:12","call_conversation":"LLM: Hello<br/>User: Hi"}]}`
	}
	code, out, errs := r.run("call", "+15551234567", "--agent-id", "9")
	if code != 0 || !strings.Contains(out, "Agent   Hello\nPerson  Hi") || strings.Contains(out, "someone else") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	if want := `{"agent_id":9,"to_number":"+15551234567"}`; r.requests[0].Body != want {
		t.Fatalf("sent %s, want %s", r.requests[0].Body, want)
	}
}

func TestAWriteIsNeverRetriedAndAReadIs(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) { return 503, `{"error":"busy"}` }
	r.run("calls", "dispatch", "--agent-id", "9", "--to-number", "+15551234567")
	r.wantRequests(1)
	r.requests = nil
	r.run("agents", "list")
	r.wantRequests(3)
}

func TestWrongInputSendsNothing(t *testing.T) {
	for name, args := range map[string][]string{
		"unknown nested field": {"agents", "create", "--name", "x", "--data", `{"context_breakdown":[{"title":"a","body":"b"}],"voice":{"providr":"x"}}`},
		"missing field":        {"calls", "dispatch", "--agent-id", "9"},
		"not a number":         {"agents", "get", "abc"},
		"value not allowed":    {"phone-numbers", "search", "--region", "UK"},
		"missing filter":       {"phone-numbers", "search"},
		"unknown flag":         {"agents", "list", "--colour", "red"},
		"unknown field":        {"agents", "list", "--fields", "nope"},
		"unknown command":      {"agents", "lst"},
		"unknown group":        {"agentz"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			if code, _, errs := r.run(args...); code != 3 {
				t.Errorf("exit %d, want 3: %s", code, errs)
			}
			r.wantRequests(0)
		})
	}
}

func TestDryRunSendsNothing(t *testing.T) {
	r := newRig(t)
	code, out, _ := r.run("agents", "delete", "7", "--dry-run")
	if code != 0 || !strings.Contains(out, "/agents/7") {
		t.Fatalf("exit %d: %s", code, out)
	}
	r.wantRequests(0)
}

func TestACampaignReadsItsContactsFromACSVFile(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "people.csv")
	os.WriteFile(path, []byte("\ufeffphone_number,customer_name\n+15551234567,\"Lee, Sam\"\n"), 0o600)
	code, _, errs := r.run("bulk-calls", "create", "--name", "May", "--phone-number-id", "4", "--contact-list", "@"+path)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	want := `{"contact_list":[{"customer_name":"Lee, Sam","phone_number":"+15551234567"}],"name":"May","phone_number_id":"4"}`
	if r.requests[0].Body != want {
		t.Fatalf("sent %s", r.requests[0].Body)
	}
}

func TestAPathValueCannotReachAnotherRoute(t *testing.T) {
	r := newRig(t)
	r.run("workflows", "get-node-type", "../../agents?x=1")
	r.wantRequests(1)
	if got := r.requests[0].URL; got != "/workflow-node-types/..%2F..%2Fagents%3Fx=1" {
		t.Fatalf("sent %s", got)
	}
}

func TestADryRunLeavesTheSavedSignInAlone(t *testing.T) {
	r := newRig(t)
	t.Setenv("OMNIDIM_API_KEY", "")
	r.answer = func(received) (int, string) { return 200, `{"organization":{"name":"Acme"}}` }
	if code, out, errs := r.run("logout", "--dry-run"); code != 0 || !strings.Contains(out+errs, "No sign-in was saved") {
		t.Fatalf("exit %d: %s%s", code, out, errs)
	}
	r.input = "first-key-1234\n"
	if code, _, errs := r.run("login"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	path := filepath.Join(os.Getenv("HOME"), ".config", "omnidim", "credentials")
	r.requests = nil
	r.input = "second-key-5678\n"
	if code, _, _ := r.run("login", "--dry-run"); code != 3 {
		t.Errorf("login --dry-run: exit %d, want 3", code)
	}
	if len(r.requests) != 0 {
		t.Errorf("login --dry-run sent %d requests", len(r.requests))
	}
	if code, out, errs := r.run("logout", "--dry-run"); code != 0 || !strings.Contains(out+errs, "Would remove") {
		t.Errorf("logout --dry-run: exit %d: %s%s", code, out, errs)
	}
	if code, out, _ := r.run("logout", "--dry-run", "--json"); code != 0 || !strings.Contains(out, `"would_remove": true`) {
		t.Errorf("logout --dry-run --json: exit %d: %s", code, out)
	}
	if saved, err := os.ReadFile(path); err != nil || string(saved) != "first-key-1234\n" {
		t.Fatalf("the saved key changed: %q %v", saved, err)
	}
}

func TestStatusAndDoctorSendNothingInADryRun(t *testing.T) {
	for _, command := range []string{"status", "doctor"} {
		r := newRig(t)
		if code, _, errs := r.run(command, "--dry-run"); code != 3 || !strings.Contains(errs, "only reads") {
			t.Errorf("%s: exit %d: %s", command, code, errs)
		}
		if len(r.requests) != 0 {
			t.Errorf("%s sent %d requests", command, len(r.requests))
		}
	}
}

func TestADryRunShowsThatLogoutRemovesAnEmptyFile(t *testing.T) {
	r := newRig(t)
	t.Setenv("OMNIDIM_API_KEY", "")
	path := filepath.Join(os.Getenv("HOME"), ".config", "omnidim", "credentials")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := r.run("logout", "--dry-run", "--json"); !strings.Contains(out, `"would_remove": true`) {
		t.Errorf("dry run: %s", out)
	}
	if _, out, _ := r.run("logout", "--json"); !strings.Contains(out, `"removed": true`) {
		t.Errorf("logout: %s", out)
	}
}

func TestADryRunOfLogoutFailsWhereLogoutFails(t *testing.T) {
	r := newRig(t)
	t.Setenv("OMNIDIM_API_KEY", "")
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".config"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dry, _, _ := r.run("logout", "--dry-run")
	real, _, _ := r.run("logout")
	if dry != real {
		t.Fatalf("logout --dry-run: exit %d, logout: exit %d", dry, real)
	}
	if runtime.GOOS != "windows" && real == 0 {
		t.Fatal("logout reported success for a sign-in it could not read")
	}
}

func TestLoginSavesOnlyAKeyThatWorks(t *testing.T) {
	r := newRig(t)
	t.Setenv("OMNIDIM_API_KEY", "")
	r.input = "new-key-5678\n"
	r.answer = func(received) (int, string) { return 401, `{"error":"unauthorized"}` }
	path := filepath.Join(os.Getenv("HOME"), ".config", "omnidim", "credentials")
	if code, _, _ := r.run("login"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("saved a key that was refused")
	}
	r.answer = func(received) (int, string) { return 200, `{"organization":{"name":"Acme"}}` }
	if code, _, errs := r.run("login"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("others can read the key: %v", info.Mode())
	}
	r.requests = nil
	r.run("agents", "list")
	if r.requests[0].Key != "new-key-5678" {
		t.Fatalf("used key %q", r.requests[0].Key)
	}
}

func TestDoctorExplainsARefusedVariableThatHidesAGoodSignIn(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(os.Getenv("HOME"), ".config", "omnidim", "credentials")
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte("good-key-5678\n"), 0o600)
	r.answer = func(got received) (int, string) {
		if got.Key == "good-key-5678" {
			return 200, `{}`
		}
		return 401, `{"error":"unauthorized"}`
	}
	code, _, errs := r.run("doctor")
	if code != 2 || !strings.Contains(errs, "Your saved sign-in works, but OMNIDIM_API_KEY is used first") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestTextFromACallCannotControlTheTerminal(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) {
		return 200, `{"bots":[{"id":1,"name":"\u001b[2Jbad\u202e"}],"total_records":1}`
	}
	_, out, _ := r.run("agents", "list")
	if strings.ContainsAny(out, "\x1b\u202e") || !strings.Contains(out, "bad") {
		t.Fatalf("printed %q", out)
	}
}

func TestErrorsAreJSONForScripts(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) { return 404, `{"error":"no such agent","ref":"abc"}` }
	code, out, errs := r.run("agents", "get", "7", "--json")
	var failure struct {
		Error struct {
			Code, Message string
			RequestID     string `json:"request_id"`
		}
	}
	if err := json.Unmarshal([]byte(errs), &failure); err != nil {
		t.Fatalf("%v in %q", err, errs)
	}
	if code != 1 || out != "" || failure.Error.Message != "no such agent" || failure.Error.RequestID != "abc" {
		t.Fatalf("exit %d, out %q, %+v", code, out, failure)
	}
}

func TestCursorSetupKeepsOtherServers(t *testing.T) {
	newRig(t)
	path := filepath.Join(os.Getenv("HOME"), ".cursor", "mcp.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"mcpServers":{"other":{"url":"https://example.com"}}}`), 0o600)
	if err := cursorAt(path).add(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "https://example.com") || !strings.Contains(string(raw), mcpURL) {
		t.Fatalf("wrote %s", raw)
	}
	os.WriteFile(path, []byte(`{ // comment`), 0o600)
	if err := cursorAt(path).add(); err == nil {
		t.Fatal("overwrote a file it could not read")
	}
}

func TestAnUploadSendsTheFile(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "a.pdf")
	os.WriteFile(path, []byte("%PDF"), 0o600)
	data := `{"filename":"a.pdf","file":"` + base64.StdEncoding.EncodeToString([]byte("%PDF")) + `"}`
	if code, _, errs := r.run("knowledge-base", "upload-file", "--data", data); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if code, _, errs := r.run("whatsapp", "upload-media", "--phone-number-id", "4", "--type", "document", "--file", path); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	last := r.requests[len(r.requests)-1]
	if !strings.Contains(last.Body, "%PDF") || !strings.Contains(last.Body, `filename="a.pdf"`) || !strings.HasSuffix(strings.TrimSpace(last.Body), "--") {
		t.Fatalf("sent %q", last.Body)
	}
}

func cursorAt(path string) serverConfig {
	return serverConfig{path, "mcpServers", map[string]any{"url": mcpURL}}
}
