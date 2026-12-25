package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/Omnidim/omnidim-cli/internal/exit"
)

const (
	ctrlC     = 3
	ctrlD     = 4
	ctrlH     = 8
	ctrlU     = 21
	escape    = 27
	backspace = 127
)

const (
	shownEachEnd   = 4
	shortestHinted = 20
	widestKey      = 44
)

func maskKey(value string, finished bool) string {
	typed := []rune(value)
	if len(typed) < shortestHinted {
		return strings.Repeat("*", len(typed))
	}
	stars := min(len(typed), widestKey) - 2*shownEachEnd
	end := strings.Repeat("*", shownEachEnd)
	if finished {
		end = string(typed[len(typed)-shownEachEnd:])
	}
	return string(typed[:shownEachEnd]) + strings.Repeat("*", stars) + end
}

func (a *app) redraw(before, after string) {
	was, is := len([]rune(before)), len([]rune(after))
	leftover := max(was-is, 0)
	fmt.Fprint(a.Err, strings.Repeat("\b", was)+after+strings.Repeat(" ", leftover)+strings.Repeat("\b", leftover))
}

func (a *app) typeKey(ctx context.Context) (string, error) {
	restore, err := a.RawInput()
	if err != nil {
		return "", err
	}
	defer a.note("")
	defer restore()
	var typed []rune
	shown := ""
	for {
		char, _, err := a.input.ReadRune()
		if ctx.Err() != nil {
			return "", exit.Stopped()
		}
		if err != nil {
			return "", err
		}
		switch char {
		case '\r', '\n':
			if len(typed) == 0 && a.input.Buffered() > 0 {
				continue
			}
			a.redraw(shown, maskKey(string(typed), true))
			_, err := a.input.Discard(a.input.Buffered())
			return string(typed), err
		case ctrlC:
			return "", exit.Stopped()
		case ctrlD:
			if len(typed) == 0 {
				return "", io.EOF
			}
		case backspace, ctrlH:
			typed = typed[:max(len(typed)-1, 0)]
		case ctrlU:
			typed = nil
		case escape:
			a.skipEscape()
		default:
			if unicode.IsPrint(char) {
				typed = append(typed, char)
			}
		}
		if a.input.Buffered() == 0 {
			next := maskKey(string(typed), false)
			a.redraw(shown, next)
			shown = next
		}
	}
}

func (a *app) skipEscape() {
	if a.input.Buffered() == 0 {
		return
	}
	if opener, _ := a.input.ReadByte(); opener != '[' && opener != 'O' {
		return
	}
	for a.input.Buffered() > 0 {
		if final, _ := a.input.ReadByte(); final >= '@' && final <= '~' {
			return
		}
	}
}
