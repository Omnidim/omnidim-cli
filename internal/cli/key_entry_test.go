package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Omnidim/omnidim-cli/internal/exit"
)

func onScreen(written string) string {
	var line []rune
	at := 0
	for _, char := range written {
		switch {
		case char == '\b':
			at--
		case char == '\n':
		case at < len(line):
			line[at] = char
			at++
		default:
			line = append(line, char)
			at++
		}
	}
	return strings.TrimRight(string(line), " ")
}

func typeKeys(chunks ...string) (string, string, error) {
	var readers []io.Reader
	for _, chunk := range chunks {
		readers = append(readers, strings.NewReader(chunk))
	}
	var shown bytes.Buffer
	a := &app{Streams: Streams{Err: &shown, RawInput: noRawInput}, input: bufio.NewReader(io.MultiReader(readers...))}
	value, err := a.typeKey(context.Background())
	return value, onScreen(shown.String()), err
}

func TestTypingAKey(t *testing.T) {
	long := "abcd" + strings.Repeat("x", 92) + "wxyz"
	for name, test := range map[string]struct {
		chunks       []string
		value, shown string
	}{
		"pasted":                  {[]string{"abcd1234567890123456wxyz", "\r"}, "abcd1234567890123456wxyz", "abcd****************wxyz"},
		"pasted with Enter":       {[]string{"abcd1234567890123456wxyz\r"}, "abcd1234567890123456wxyz", "abcd****************wxyz"},
		"pasted between newlines": {[]string{"\nabcd1234567890123456wxyz", "\r\n"}, "abcd1234567890123456wxyz", "abcd****************wxyz"},
		"short is all hidden":     {[]string{"a", "b", "c", "\r"}, "abc", "***"},
		"backspace":               {[]string{"a", "b", "\x7f", "\x7f", "\x7f", "c", "\r"}, "c", "*"},
		"cleared and pasted":      {[]string{"wrong", "\x15", "right", "\r"}, "right", "*****"},
		"arrow keys":              {[]string{"ab", "\x1b[D", "\x1bOA", "c", "\r"}, "abc", "***"},
		"long keeps to one line":  {[]string{long, "\r"}, long, "abcd" + strings.Repeat("*", 36) + "wxyz"},
	} {
		t.Run(name, func(t *testing.T) {
			value, shown, err := typeKeys(test.chunks...)
			if err != nil || value != test.value || shown != test.shown {
				t.Fatalf("got %q showing %q, %v", value, shown, err)
			}
		})
	}
}

func TestCtrlCWhileTypingAKey(t *testing.T) {
	_, _, err := typeKeys("abc", "\x03")
	if err == nil || exit.From(err).Code != exit.Interrupted {
		t.Fatal(err)
	}
	if _, _, err := typeKeys("\x04"); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}

func TestAWrongKeyCanBePastedAgain(t *testing.T) {
	r := newRig(t)
	r.answer = func(received) (int, string) {
		if len(r.requests) == 1 {
			return 401, `{"error":"bad key"}`
		}
		return 200, `{"organization":{"name":"Acme"}}`
	}
	var errs bytes.Buffer
	code := Run(context.Background(), []string{"login"}, Streams{
		In:  io.MultiReader(strings.NewReader("old-key-1234\r"), strings.NewReader("new-key-5678\r")),
		Out: &errs, Err: &errs, Interactive: true, RawInput: noRawInput,
	})
	if code != 0 || !strings.Contains(errs.String(), "Signed in to Acme") || strings.Contains(errs.String(), "key-1234") {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
}
