package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/Omnidim/omnidim-cli/internal/api"
	"github.com/Omnidim/omnidim-cli/internal/credentials"
	"github.com/Omnidim/omnidim-cli/internal/exit"
)

func (a *app) setup() *cobra.Command {
	command := &cobra.Command{
		Use: "setup", Short: "Sign in, connect your coding agents and make a first call",
		Args: unknownSubcommand, RunE: a.guide,
	}
	command.AddCommand(a.setupAgent())
	return command
}

func (a *app) guide(cmd *cobra.Command, _ []string) error {
	if !a.Interactive {
		return exit.Input("setup asks questions, so it needs a terminal", "In a script, set "+credentials.EnvironmentVariable+" and run `omnidim setup agent <name>`.")
	}
	if a.dryRun {
		return exit.Input("setup cannot do a dry run", "See what it would add with `omnidim setup agent --dry-run`.")
	}
	ctx := cmd.Context()
	if os.Getenv("OMNIDIM_LOGO_SHOWN") == "" {
		a.printLogo()
	}
	defer a.explainOldVariable()
	for _, step := range []struct {
		title string
		run   func(context.Context) error
	}{{"Sign in", a.signInStep}, {"Coding agents", a.agentStep}, {"First call", a.firstCallStep}} {
		a.note("  %s", a.teal(step.title))
		if err := a.indented(func() error { return step.run(ctx) }); err != nil {
			return err
		}
		a.note("")
	}
	return nil
}

type indenter struct {
	to        io.Writer
	lineStart bool
}

func (w *indenter) Write(text []byte) (int, error) {
	var out strings.Builder
	for _, char := range string(text) {
		if w.lineStart && char != '\n' {
			out.WriteString("    ")
		}
		out.WriteRune(char)
		w.lineStart = char == '\n'
	}
	_, err := io.WriteString(w.to, out.String())
	return len(text), err
}

func (a *app) indented(run func() error) error {
	out, errs := a.Out, a.Err
	defer func() { a.Out, a.Err = out, errs }()
	shared := &indenter{to: errs, lineStart: true}
	a.Out, a.Err = shared, shared
	return run()
}

func (a *app) signInStep(ctx context.Context) error {
	for {
		key, ok, _ := credentials.Current()
		if !ok {
			break
		}
		found, err := a.tryCurrent(ctx, key)
		if err == nil {
			a.note("Signed in%s", toOrganization(found))
			return nil
		}
		if exit.From(err).Code != exit.NotSignedIn {
			return err
		}
		if key.Source == credentials.FromFile {
			a.note("Your saved key no longer works.")
			break
		}
		a.note("The key in %s does not work, so setup skips it.", credentials.EnvironmentVariable)
		if err := os.Unsetenv(credentials.EnvironmentVariable); err != nil {
			return err
		}
		a.oldVariable = true
	}
	found, err := a.signIn(ctx)
	if err != nil {
		return err
	}
	a.note("Signed in%s", toOrganization(found))
	return nil
}

func (a *app) tryCurrent(ctx context.Context, key credentials.Key) (account, error) {
	if !couldBeKey(key.Value) {
		return account{}, &exit.Error{Code: exit.NotSignedIn, Message: "that does not look like an API key"}
	}
	client, err := api.New(key.Value)
	if err != nil {
		return account{}, err
	}
	return a.checkKey(ctx, client)
}

func removeVariable(system string) (command, place string) {
	if system == "windows" {
		return "Remove-Item Env:" + credentials.EnvironmentVariable, "Environment Variables in Windows settings"
	}
	return "unset " + credentials.EnvironmentVariable, "the file that sets it, such as ~/.zshrc or ~/.bashrc"
}

func (a *app) explainOldVariable() {
	if !a.oldVariable {
		return
	}
	command, place := removeVariable(runtime.GOOS)
	a.note("  %s", a.teal("Remove the old key"))
	a.note("    Other commands still use it in this terminal. To stop that, run:")
	a.note("      %s", command)
	a.note("    Then delete it from %s.\n", place)
}

func (a *app) agentStep(ctx context.Context) error {
	found := foundAgents()
	if len(found) == 0 {
		a.note("None found on this computer")
		return nil
	}
	names := make([]string, len(found))
	for i, agent := range found {
		names[i] = agent.name
	}
	a.note("%s", wrap(strings.Join(names, ", "), min(a.Width, 80)-4))
	yes, err := a.confirm("Add OmniDimension to them? [Y/n] ")
	if err != nil || !yes {
		return err
	}
	results, failed := a.addTo(ctx, found)
	if ctx.Err() != nil {
		return exit.Stopped()
	}
	for _, problem := range failed {
		a.note("%s", problem)
	}
	if ready := len(results) - len(failed); ready > 0 {
		a.note("Ready in %d. How to sign in to each: omnidim setup agent", ready)
	}
	return nil
}

func wrap(text string, width int) string {
	var lines []string
	line := ""
	for _, part := range strings.SplitAfter(text, ", ") {
		if line != "" && len(line)+len(strings.TrimSpace(part)) > width {
			lines = append(lines, strings.TrimSpace(line))
			line = ""
		}
		line += part
	}
	return strings.Join(append(lines, line), "\n")
}

var phoneNumber = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

func (a *app) firstCallStep(ctx context.Context) error {
	client, err := a.client()
	if err != nil {
		return err
	}
	bots, err := a.fetchBots(ctx, client)
	if err != nil {
		return err
	}
	if len(bots) == 0 {
		a.note("You have no agents yet. Make one at https://omnidim.io, then run omnidim call.")
		return nil
	}
	number, err := a.askNumber()
	if err != nil {
		return err
	}
	if number == "" {
		a.note("Later: omnidim call <your number>")
		return nil
	}
	call := a.call()
	call.SetContext(ctx)
	return call.RunE(call, []string{number})
}

func (a *app) askNumber() (string, error) {
	for {
		answer, err := a.ask("Your number, for a real paid call (Enter to skip): ")
		if err != nil || answer == "" {
			return "", err
		}
		number := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(answer)
		if phoneNumber.MatchString(number) {
			return number, nil
		}
		a.note("Start with + and the country code, such as +15551234567.")
	}
}

func (a *app) confirm(question string) (bool, error) {
	answer, err := a.ask(question)
	if err != nil {
		return false, err
	}
	return answer == "" || strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes"), nil
}

func (a *app) setupAgent() *cobra.Command {
	var ids []string
	about := "Add OmniDimension's skills and tools to your coding agents. With no name, every one found here is set up.\n"
	for _, agent := range codingAgents() {
		ids = append(ids, agent.id)
		about += fmt.Sprintf("\n  %-10s %s", agent.id, agent.name)
	}
	return &cobra.Command{
		Use: "agent [name]", Short: "Add OmniDimension to your coding agents", Long: about, ValidArgs: ids,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 1 {
				return exit.Input("name one coding agent, or none for every one found", "")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			chosen := foundAgents()
			if len(args) == 1 {
				chosen = nil
				for _, agent := range codingAgents() {
					if agent.id == args[0] {
						chosen = []codingAgent{agent}
					}
				}
				if chosen == nil {
					return exit.Input(fmt.Sprintf("unknown coding agent %q", args[0]), "Use one of: "+strings.Join(ids, ", ")+".")
				}
			}
			if len(chosen) == 0 {
				return exit.Input("no coding agent found on this computer", "For any agent that reads the shared skills folder, run `omnidim setup agent skills`.")
			}
			results, failed := a.addTo(cmd.Context(), chosen)
			if cmd.Context().Err() == nil && !a.dryRun {
				a.printSignIn(chosen, results)
			}
			if a.json {
				if err := a.printJSON(results); err != nil {
					return err
				}
			}
			if cmd.Context().Err() != nil {
				return exit.Stopped()
			}
			if len(failed) > 0 {
				return errors.New(strings.Join(failed, "\n"))
			}
			return nil
		},
	}
}

func foundAgents() []codingAgent {
	var found []codingAgent
	for _, agent := range codingAgents() {
		if !agent.onlyByName && agent.found() {
			found = append(found, agent)
		}
	}
	return found
}

func (a *app) addTo(ctx context.Context, agents []codingAgent) (map[string]string, []string) {
	type outcome struct {
		agent codingAgent
		err   error
	}
	results := map[string]string{}
	var failed []string
	if a.dryRun {
		for _, agent := range agents {
			results[agent.id] = "would add"
			a.note("Would add it to %s", agent.name)
		}
		return results, nil
	}
	skillsOnce := sync.OnceValues(func() (skillFiles, error) { return downloadSkills(ctx) })
	finished := make(chan outcome, len(agents))
	for _, agent := range agents {
		go func() {
			err := agent.install(ctx)
			if agent.skillsIn != "" && (err == nil || errors.Is(err, errAlreadyThere)) {
				skills, failure := skillsOnce()
				if failure == nil {
					failure = skills.writeTo(agent.skillsIn)
				}
				if failure != nil {
					err = failure
				}
			}
			finished <- outcome{agent, err}
		}()
	}
	names := make([]string, len(agents))
	for i, agent := range agents {
		names[i] = agent.name
	}
	shown := a.showProgress(names)
	redraw, stop := shown.redraws()
	defer stop()
	for len(results) < len(agents) {
		var done outcome
		select {
		case <-redraw:
			shown.draw()
			continue
		case done = <-finished:
		}
		if done.err == nil || errors.Is(done.err, errAlreadyThere) {
			shown.end(done.agent.name, "✓")
		} else {
			shown.end(done.agent.name, "✗")
		}
		switch {
		case done.err == nil:
			results[done.agent.id] = "added"
		case errors.Is(done.err, errAlreadyThere):
			results[done.agent.id] = done.err.Error()
		default:
			results[done.agent.id] = done.err.Error()
			failed = append(failed, done.agent.name+": "+done.err.Error())
		}
	}
	slices.Sort(failed)
	return results, failed
}

func (a *app) printSignIn(agents []codingAgent, results map[string]string) {
	a.note("Sign in once in each:")
	for _, agent := range agents {
		name := a.teal(fmt.Sprintf("%-14s", agent.name))
		switch results[agent.id] {
		case "added":
			a.note("  %s %s", name, agent.signIn)
		case errAlreadyThere.Error():
			a.note("  %s %s (no change)", name, agent.signIn)
		}
	}
}

func (a *app) commands() *cobra.Command {
	return &cobra.Command{Use: "commands", Short: "List every command, for scripts and coding agents", Args: noValues, RunE: func(*cobra.Command, []string) error {
		if !a.json {
			for _, op := range a.catalog.Operations {
				fmt.Fprintf(a.Out, "%-48s %s\n", op.Command, op.Title)
			}
			return nil
		}
		listed := make([]map[string]any, 0, len(a.catalog.Operations))
		for _, op := range a.catalog.Operations {
			var needed []string
			for _, field := range op.Fields {
				if field.Required && field.In == "path" {
					needed = append(needed, "<"+flagName(field.Name)+">")
				} else if field.Required && field.Name != "Idempotency-Key" {
					needed = append(needed, "--"+flagName(field.Name))
				}
			}
			listed = append(listed, map[string]any{"command": "omnidim " + op.Command, "title": op.Title, "deletes": op.Deletes(), "description": op.Description, "required": needed})
		}
		return a.printJSON(listed)
	}}
}
