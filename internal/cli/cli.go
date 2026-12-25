package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Omnidim/omnidim-cli/internal/api"
	"github.com/Omnidim/omnidim-cli/internal/catalog"
	"github.com/Omnidim/omnidim-cli/internal/credentials"
	"github.com/Omnidim/omnidim-cli/internal/exit"
	"github.com/Omnidim/omnidim-cli/internal/version"
)

type Streams struct {
	In          io.Reader
	Out         io.Writer
	Err         io.Writer
	Interactive bool
	RawInput    func() (func(), error)
	HideTyping  func() func()
	Width       int
	Colour      bool
}

func SystemStreams() Streams {
	width := 0
	if term.IsTerminal(int(os.Stdout.Fd())) {
		width, _, _ = term.GetSize(int(os.Stdout.Fd()))
	}
	return Streams{
		Width: width, Colour: width > 0 && term.IsTerminal(int(os.Stderr.Fd())) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && turnOnColour(os.Stderr),
		In: os.Stdin, Out: os.Stdout, Err: os.Stderr,
		Interactive: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd())),
		HideTyping:  func() func() { return hideTypingInForeground(os.Stdin) },
		RawInput: func() (func(), error) {
			before, err := term.MakeRaw(int(os.Stdin.Fd()))
			if err != nil {
				return nil, err
			}
			return func() { _ = term.Restore(int(os.Stdin.Fd()), before) }, nil
		},
	}
}

type app struct {
	Streams
	input   *bufio.Reader
	catalog *catalog.Catalog
	json    bool
	fields  []string
	dryRun  bool
	yes     bool

	oldVariable bool
}

func Run(ctx context.Context, args []string, streams Streams) int {
	a := &app{Streams: streams, input: bufio.NewReader(stoppable{ctx, streams.In})}
	root, err := a.root()
	if err == nil {
		root.SetArgs(args)
		root.SetIn(streams.In)
		root.SetOut(streams.Out)
		root.SetErr(streams.Err)
		err = root.ExecuteContext(ctx)
	}
	if err == nil {
		return 0
	}
	failure := exit.From(err)
	a.reportFailure(failure)
	return int(failure.Code)
}

func (a *app) reportFailure(failure *exit.Error) {
	if a.json {
		detail := map[string]any{"code": failure.Kind(), "message": failure.Message, "exit_code": int(failure.Code)}
		if failure.Hint != "" {
			detail["hint"] = failure.Hint
		}
		if failure.RequestID != "" {
			detail["request_id"] = failure.RequestID
		}
		raw, _ := json.Marshal(map[string]any{"error": detail})
		fmt.Fprintln(a.Err, string(raw))
		return
	}
	fmt.Fprintln(a.Err, "Error: "+safe(failure.Message))
	if failure.Hint != "" {
		fmt.Fprintln(a.Err, failure.Hint)
	}
	if failure.RequestID != "" {
		fmt.Fprintln(a.Err, "Request id, for support: "+safe(failure.RequestID))
	}
}

func (a *app) root() (*cobra.Command, error) {
	loaded, err := catalog.Load()
	if err != nil {
		return nil, err
	}
	a.catalog = loaded
	root := &cobra.Command{
		Use:   "omnidim",
		Short: "Build voice AI agents and make phone calls from your terminal",
		Long: "Build voice AI agents and make phone calls from your terminal.\n\n" +
			"Start here:\n  omnidim setup\n  omnidim agents list\n  omnidim call +15551234567 --agent-id 123",
		Version:       version.Version,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          unknownSubcommand,
		RunE:          a.welcome,
	}
	root.SetVersionTemplate("omnidim {{.Version}}\n")
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		a.json = a.json || wantsJSON(cmd)
		return exit.Input(err.Error(), "See `"+cmd.CommandPath()+" --help`.")
	})
	flags := root.PersistentFlags()
	flags.BoolVar(&a.json, "json", false, "print the full answer as JSON")
	flags.StringSliceVar(&a.fields, "fields", nil, "show only these fields, such as id,name")
	flags.BoolVar(&a.dryRun, "dry-run", false, "show the request and send nothing")
	root.AddGroup(&cobra.Group{ID: "start", Title: "Start:"}, &cobra.Group{ID: "api", Title: "Your account:"})
	for _, command := range []*cobra.Command{a.login(), a.logout(), a.status(), a.doctor(), a.call(), a.setup(), a.commands()} {
		command.GroupID = "start"
		root.AddCommand(command)
	}
	a.addGenerated(root)
	return root, nil
}

func wantsJSON(cmd *cobra.Command) bool {
	for _, arg := range os.Args {
		if arg == "--json" {
			return true
		}
	}
	return cmd.Flags().Changed("json")
}

func (a *app) client() (*api.Client, error) {
	key, ok, err := credentials.Current()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &exit.Error{Code: exit.NotSignedIn, Message: "you are not signed in", Hint: "Run `omnidim login`, or set " + credentials.EnvironmentVariable + "."}
	}
	return api.New(key.Value)
}

func (a *app) ask(question string) (string, error) {
	fmt.Fprint(a.Err, question)
	answer, err := a.readLine()
	if w, ok := a.Err.(*indenter); ok {
		w.lineStart = true
	}
	return answer, err
}

func (a *app) readLine() (string, error) {
	line, err := a.input.ReadString('\n')
	var stopped *exit.Error
	if errors.As(err, &stopped) {
		return "", stopped
	}
	if err != nil && line == "" {
		return "", &exit.Error{Code: exit.Interrupted, Message: "stopped: no answer"}
	}
	return strings.TrimSpace(line), nil
}

type stoppable struct {
	ctx  context.Context
	from io.Reader
}

func (s stoppable) Read(into []byte) (int, error) {
	raw, err := orStopped(s.ctx, func() ([]byte, error) {
		chunk := make([]byte, len(into))
		count, err := s.from.Read(chunk)
		return chunk[:count], err
	})
	return copy(into, raw), err
}

func orStopped[T any](ctx context.Context, read func() (T, error)) (T, error) {
	type answer struct {
		value T
		err   error
	}
	answered := make(chan answer, 1)
	go func() {
		value, err := read()
		answered <- answer{value, err}
	}()
	select {
	case <-ctx.Done():
		var none T
		return none, exit.Stopped()
	case got := <-answered:
		return got.value, got.err
	}
}

func (a *app) note(format string, values ...any) {
	fmt.Fprintf(a.Err, format+"\n", values...)
}

func safe(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 32 || (r >= 127 && r < 160) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, text)
}
