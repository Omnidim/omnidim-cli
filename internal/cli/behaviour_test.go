package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/Omnidim/omnidim-cli/internal/catalog"
)

func TestAWriteShowsItsWholeAnswer(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) {
		return 200, `{"success":true,"requestId":55,"warnings":[],"notes":[{"text":"x"}]}`
	}
	_, out, errs := r.run("calls", "dispatch", "--agent-id", "9", "--to-number", "+15551234567")
	if !strings.Contains(out, "55") {
		t.Fatalf("the call id is missing: %q %q", out, errs)
	}
	if code, out, errs := r.run("calls", "dispatch", "--agent-id", "9", "--to-number", "+15551234567", "--fields", "requestId", "--json"); code != 0 || !strings.Contains(out, `"requestId": 55`) {
		t.Fatalf("exit %d: %q %q", code, out, errs)
	}
}

func TestOneRecordThatIsMissingIsAnError(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) { return 200, `{"call_log_data":[],"total_records":0}` }
	if code, _, _ := r.run("calls", "get-log", "7"); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if code, _, _ := r.run("calls", "list-logs"); code != 0 {
		t.Fatalf("an empty list gave exit %d", code)
	}
	r.answer = func(received) (int, string) { return 200, `{"options":[]}` }
	if code, _, errs := r.run("workflows", "list-field-options", "call", "agent"); code != 0 {
		t.Fatalf("an empty option list gave exit %d: %s", code, errs)
	}
}

func TestARecordKeepsItsOwnFieldsBesideAList(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) {
		return 200, `{"id":7,"name":"Desk","context_breakdown":[{"title":"a"}]}`
	}
	code, out, errs := r.run("agents", "get", "7", "--fields", "name")
	if code != 0 || !strings.Contains(out, "Desk") {
		t.Fatalf("exit %d: %q %q", code, out, errs)
	}
}

func callAnswers(status string) func(received) (int, string) {
	return func(got received) (int, string) {
		if got.Method == "POST" {
			return 200, `{"requestId":55}`
		}
		return 200, `{"call_log_data":[{"id":2,"call_request_id":{"id":55},"call_status":"` + status + `"}]}`
	}
}

func TestACallEndsOnAnyStatusThatIsNotStillGoing(t *testing.T) {
	pollEvery = time.Millisecond
	for status, code := range map[string]int{"voicemail_detected": 0, "canceled": 0, "busy": 0, "in-progress": 1, "ringing": 1} {
		r := newRig(t)
		r.answer = callAnswers(status)
		if got, _, errs := r.run("call", "+15551234567", "--agent-id", "9", "--timeout", "200ms"); got != code {
			t.Errorf("%s: exit %d, want %d: %s", status, got, code, errs)
		}
	}
}

func TestWaitingStopsOnAnErrorThatWillNotPass(t *testing.T) {
	pollEvery = time.Millisecond
	r := newRig(t)
	r.answer = func(got received) (int, string) {
		if got.Method == "POST" {
			return 200, `{"requestId":55}`
		}
		return 403, `{"error":"no access to call logs"}`
	}
	_, _, errs := r.run("call", "+15551234567", "--agent-id", "9", "--timeout", "300ms")
	r.wantRequests(2)
	if !strings.Contains(errs, "no access") || !strings.Contains(errs, "Do not place it again") {
		t.Fatal(errs)
	}
}

func runWithContext(ctx context.Context, in io.Reader, args ...string) int {
	return Run(ctx, args, Streams{In: in, Out: io.Discard, Err: io.Discard, Interactive: true, ReadSecret: func() (string, error) {
		raw, err := io.ReadAll(in)
		return string(raw), err
	}})
}

func TestCtrlCStopsAtOnce(t *testing.T) {
	pollEvery = time.Millisecond
	r := newRig(t)
	r.answer = callAnswers("ringing")
	for name, args := range map[string][]string{
		"delete question": {"agents", "delete", "7"},
		"sign in":         {"login"},
		"waiting":         {"call", "+15551234567", "--agent-id", "9"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(50*time.Millisecond, cancel)
			silent, writer := io.Pipe()
			defer writer.Close()
			done := make(chan int, 1)
			go func() { done <- runWithContext(ctx, silent, args...) }()
			select {
			case code := <-done:
				if code != 130 {
					t.Fatalf("exit %d, want 130", code)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("still running")
			}
		})
	}
}

func TestAPurchaseWithNoClearAnswerGivesTheKeyToRetryWith(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) { return 504, `{"error":"timed out","request_id":"abc"}` }
	_, _, errs := r.run("phone-numbers", "purchase", "--phone-number", "+15551234567", "--region", "US", "--carrier", "Carrier 1")
	r.wantRequests(1)
	key := r.requests[0].Header.Get("Idempotency-Key")
	if key == "" || !strings.Contains(errs, "--idempotency-key "+key) || !strings.Contains(errs, "may have gone through") {
		t.Fatalf("key %q: %s", key, errs)
	}
}

func TestADryRunHidesSecrets(t *testing.T) {
	r := newRig(t)
	r.input = "hunter2"
	code, out, errs := r.run("phone-numbers", "import-sip-trunk", "--data", `{"phone_number":"+15551234567","sip_trunk_name":"a","sip_host":"sip.example.com","sip_password":"hunter2"}`, "--dry-run")
	if strings.Contains(out+errs, "hunter2") {
		t.Fatalf("exit %d printed the secret: %s", code, out)
	}
	if !strings.Contains(out, "(hidden)") {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
}

func TestAFlagCanSendAFileAsBase64OrText(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "a.pdf")
	if err := os.WriteFile(path, []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := r.run("knowledge-base", "upload-file", "--filename", "@"+path, "--file", "fileb://"+path); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if want := `{"file":"JVBERg==","filename":"%PDF"}`; r.requests[0].Body != want {
		t.Fatalf("sent %s", r.requests[0].Body)
	}
}

func TestCursorSetupLeavesAnExistingServerAlone(t *testing.T) {
	newRig(t)
	path := filepath.Join(t.TempDir(), "mcp.json")
	mine := []byte(`{"mcpServers":{"omnidim":{"url":"https://example.com","headers":{"a":"b"}}}}`)
	for content, unchanged := range map[string]bool{string(mine): true, "null": false} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := addServer(path); errors.Is(err, errAlreadyThere) != unchanged || (err != nil && !unchanged) {
			t.Fatal(err)
		}
		if raw, _ := os.ReadFile(path); bytes.Equal(raw, []byte(content)) != unchanged {
			t.Fatalf("%s became %s", content, raw)
		}
	}
}

func TestAListShowsWhatSitsBesideIt(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) {
		return 200, `{"success":true,"code":"AB12","url":"https://example.com/r","referees":[]}`
	}
	if _, out, _ := r.run("account", "get-referrals"); !strings.Contains(out, "AB12") || !strings.Contains(out, "https://example.com/r") {
		t.Fatalf("printed %q", out)
	}
	r.answer = func(received) (int, string) {
		return 200, `{"data":[{"id":1,"name":"Desk"}],"has_more":true,"next_cursor":"c2"}`
	}
	if _, out, _ := r.run("workflows", "list"); !strings.Contains(out, "Desk") || !strings.Contains(out, "c2") {
		t.Fatalf("printed %q", out)
	}
}

func TestFieldsOfOneRecordAreItsOwn(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) { return 200, `{"status":"success","contact_list":[]}` }
	if code, out, errs := r.run("bulk-calls", "get", "3", "--fields", "status"); code != 0 || !strings.Contains(out, "success") {
		t.Fatalf("exit %d: %q %q", code, out, errs)
	}
}

func TestARefusedPurchaseDoesNotSayItMayHaveGoneThrough(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) { return 402, `{"error":"insufficient balance"}` }
	_, _, errs := r.run("phone-numbers", "purchase", "--phone-number", "+15551234567", "--region", "US", "--carrier", "Carrier 1")
	r.wantRequests(1)
	if !strings.Contains(errs, "insufficient balance") || strings.Contains(errs, "may have gone through") {
		t.Fatal(errs)
	}
}

func TestWaitingContinuesAfterOneServerError(t *testing.T) {
	pollEvery = time.Millisecond
	r := newRig(t)
	ended := callAnswers("completed")
	r.answer = func(got received) (int, string) {
		if len(r.requests) == 2 {
			return 500, `{"error":"server error"}`
		}
		return ended(got)
	}
	if code, _, errs := r.run("call", "+15551234567", "--agent-id", "9", "--timeout", "2s"); code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestCtrlCStopsReadingPipedInput(t *testing.T) {
	newRig(t)
	for _, args := range [][]string{{"agents", "create", "--data", "-"}, {"login"}} {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		silent, writer := io.Pipe()
		done := make(chan int, 1)
		go func() { done <- Run(ctx, args, Streams{In: silent, Out: io.Discard, Err: io.Discard}) }()
		select {
		case code := <-done:
			if code != 130 {
				t.Errorf("%v: exit %d, want 130", args, code)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("%v: still running", args)
		}
		_ = writer.Close()
	}
}

func TestSetupSaysWhenCursorAlreadyHasAServer(t *testing.T) {
	r := newRig(t)
	folder := filepath.Join(os.Getenv("HOME"), ".cursor")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "mcp.json"), []byte(`{"mcpServers":{"omnidim":{"url":"https://old.example.com"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errs := r.run("setup", "agent", "cursor")
	if code != 0 || strings.Contains(errs, "Added") || !strings.Contains(errs, "already has") {
		t.Fatalf("exit %d: %s", code, errs)
	}
}

func TestALabelledFileFieldTakesEitherPathStyle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.pdf")
	if err := os.WriteFile(path, []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	op := catalog.Operation{ContentType: "application/json", Fields: []catalog.Field{{Name: "file", In: "body", Type: "string", Base64: true}}}
	for _, value := range []string{path, "@" + path, "fileb://" + path} {
		command := &cobra.Command{}
		in := addInputs(command, op)
		if err := command.Flags().Set("file", value); err != nil {
			t.Fatal(err)
		}
		if body, err := in.body(nil); err != nil || body["file"] != "JVBERg==" {
			t.Errorf("%s gave %v, %v", value, body, err)
		}
	}
}
