package cli

import (
	_ "embed"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Omnidim/omnidim-cli/internal/credentials"
)

//go:embed logo.txt
var logo string

const logoWidth = 80

const (
	teal24  = "\x1b[38;2;19;180;174m"
	teal16  = "\x1b[36m"
	faint   = "\x1b[2m"
	noStyle = "\x1b[0m"
)

func (a *app) colour(code, text string) string {
	if !a.Colour {
		return text
	}
	return code + text + noStyle
}

func (a *app) teal(text string) string {
	if strings.Contains(os.Getenv("COLORTERM"), "truecolor") || strings.Contains(os.Getenv("COLORTERM"), "24bit") {
		return a.colour(teal24, text)
	}
	return a.colour(teal16, text)
}

func (a *app) printLogo() {
	if a.Width < logoWidth || !a.Colour {
		a.note("\n  %sDIMENSION\n", a.teal("OMNI"))
		return
	}
	fmt.Fprintln(a.Err)
	for line := range strings.Lines(logo) {
		var painted strings.Builder
		for i, part := range strings.FieldsFunc("\x00"+strings.TrimRight(line, "\n"), func(r rune) bool { return r == '{' || r == '}' }) {
			part = strings.TrimPrefix(part, "\x00")
			if i%2 == 1 {
				part = a.teal(part)
			}
			painted.WriteString(part)
		}
		a.note("  %s", painted.String())
	}
	fmt.Fprintln(a.Err)
}

func (a *app) welcome(cmd *cobra.Command, _ []string) error {
	if a.Width == 0 || !a.Interactive || a.json {
		return cmd.Help()
	}
	a.printLogo()
	a.note("  Voice AI agents, from your terminal\n")
	steps := [][2]string{
		{"Get set up", "omnidim setup"},
		{"Call someone", "omnidim call +15551234567"},
		{"See your agents", "omnidim agents list"},
	}
	if _, signedIn, _ := credentials.Current(); signedIn {
		steps = append(steps[1:], [2]string{"Add your coding agent", "omnidim setup agent"})
	}
	for _, step := range steps {
		a.note("  %s%s", a.colour(faint, fmt.Sprintf("%-24s", step[0])), step[1])
	}
	a.note("\n  %s", a.colour(faint, "Every command: omnidim --help"))
	return nil
}
