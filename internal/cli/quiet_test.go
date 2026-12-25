//go:build darwin || linux

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestKeysPressedWhileWaitingAreHiddenAndForgotten(t *testing.T) {
	keyboard, terminal, err := pty.Open()
	if err != nil {
		t.Skip(err)
	}
	defer keyboard.Close()
	defer terminal.Close()
	screen := make(chan string, 1)
	go func() {
		var shown strings.Builder
		part := make([]byte, 64)
		for !strings.Contains(shown.String(), "late") {
			count, err := keyboard.Read(part)
			if err != nil {
				break
			}
			shown.Write(part[:count])
		}
		screen <- shown.String()
	}()
	restore := hideTyping(terminal)
	if _, err := keyboard.WriteString("early\n\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	restore()
	if _, err := keyboard.WriteString("late\n"); err != nil {
		t.Fatal(err)
	}
	line := make([]byte, 64)
	count, err := terminal.Read(line)
	if err != nil || string(line[:count]) != "late\n" {
		t.Fatalf("the next question received %q, %v", line[:count], err)
	}
	if shown := <-screen; strings.Contains(shown, "early") {
		t.Fatalf("the screen showed %q", shown)
	}
}
