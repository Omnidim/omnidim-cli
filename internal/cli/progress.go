package cli

import (
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	spinner     = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
	redrawEvery = 100 * time.Millisecond
	slowAfter   = 3 * time.Second
	narrowest   = 40
)

type progress struct {
	app     *app
	names   []string
	ended   map[string]string
	started time.Time
	drawn   bool
}

func (a *app) showProgress(names []string) *progress {
	p := &progress{app: a, names: names, ended: map[string]string{}, started: time.Now()}
	if p.live() {
		p.draw()
	} else {
		a.note("Adding it to %s. This can take a few minutes.", strings.Join(names, ", "))
	}
	return p
}

func (p *progress) live() bool { return p.app.Interactive && p.app.Colour && p.app.Width >= narrowest }

func (p *progress) redraws() (<-chan time.Time, func()) {
	if !p.live() {
		return nil, func() {}
	}
	ticker := time.NewTicker(redrawEvery)
	showTyping := func() {}
	if p.app.HideTyping != nil {
		showTyping = p.app.HideTyping()
	}
	return ticker.C, func() {
		ticker.Stop()
		showTyping()
	}
}

func (p *progress) end(name, mark string) {
	p.ended[name] = mark
	if p.live() {
		p.draw()
		return
	}
	p.app.note("%s %s", mark, name)
}

func (p *progress) draw() {
	if p.drawn {
		fmt.Fprintf(unindented(p.app.Err), "\x1b[%dF", len(p.names))
	}
	p.drawn = true
	waited := time.Since(p.started)
	frames := []rune(spinner)
	frame := string(frames[int(waited/redrawEvery)%len(frames)])
	for _, name := range p.names {
		mark, over := p.ended[name]
		line := p.app.teal(mark) + " " + name
		if !over {
			line = p.app.teal(frame) + " " + name
			if waited >= slowAfter {
				line += p.app.colour(faint, fmt.Sprintf("  %d s", int(waited.Seconds())))
			}
		}
		p.app.note("\x1b[2K%s", line)
	}
}

func unindented(w io.Writer) io.Writer {
	if inner, ok := w.(*indenter); ok {
		return inner.to
	}
	return w
}
