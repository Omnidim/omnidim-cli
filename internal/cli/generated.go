package cli

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Omnidim/omnidim-cli/internal/api"
	"github.com/Omnidim/omnidim-cli/internal/catalog"
	"github.com/Omnidim/omnidim-cli/internal/exit"
	"github.com/Omnidim/omnidim-cli/internal/validate"
)

type call struct {
	op      catalog.Operation
	target  []string
	request api.Request
	body    map[string]any
}

func (a *app) addGenerated(root *cobra.Command) {
	groups := map[string]*cobra.Command{}
	for _, op := range a.catalog.Operations {
		name, _, _ := strings.Cut(op.Command, " ")
		group, ok := groups[name]
		if !ok {
			group = &cobra.Command{Use: name, Short: op.Tag, GroupID: "api", Args: unknownSubcommand, RunE: showHelp}
			groups[name] = group
			root.AddCommand(group)
		}
		group.AddCommand(a.operation(op))
	}
}

func unknownSubcommand(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	hint := "See `" + cmd.CommandPath() + " --help`."
	if close := cmd.SuggestionsFor(args[0]); len(close) > 0 {
		hint = "Did you mean `" + cmd.CommandPath() + " " + close[0] + "`?"
	}
	return exit.Input(fmt.Sprintf("%s has no command %q", cmd.CommandPath(), args[0]), hint)
}

func showHelp(cmd *cobra.Command, _ []string) error { return cmd.Help() }

func (a *app) operation(op catalog.Operation) *cobra.Command {
	_, verb, _ := strings.Cut(op.Command, " ")
	use := verb
	targets := op.FieldsIn("path")
	for _, target := range targets {
		use += " <" + flagName(target.Name) + ">"
	}
	command := &cobra.Command{
		Use: use, Short: op.Title, Long: op.Description,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == len(targets) {
				return nil
			}
			return exit.Input(fmt.Sprintf("this command takes %d value(s), not %d: %s", len(targets), len(args), cmd.UseLine()), "")
		},
	}
	inputs := addInputs(command, op)
	if op.Deletes() {
		command.Flags().BoolVarP(&a.yes, "yes", "y", false, "skip the question and delete")
	}
	command.RunE = func(cmd *cobra.Command, args []string) error {
		if err := a.checkFields(op); err != nil {
			return err
		}
		built, err := a.build(op, args, inputs)
		if err != nil {
			return err
		}
		answer, err := a.run(cmd.Context(), built)
		if err != nil || answer == nil {
			return err
		}
		return a.print(op, answer)
	}
	return command
}

func (a *app) build(op catalog.Operation, args []string, inputs *inputs) (call, error) {
	built := call{op: op, target: args, request: api.Request{Method: op.Method, Query: url.Values{}, Headers: map[string]string{}, ReadOnly: op.ReadOnly}}
	path := op.Path
	for i, target := range op.FieldsIn("path") {
		if strings.TrimSpace(args[i]) == "" || args[i] == "." || args[i] == ".." {
			return built, exit.Input(flagName(target.Name)+" is empty or not an id", "")
		}
		if _, err := typed(target, args[i]); err != nil {
			return built, err
		}
		path = strings.Replace(path, "{"+target.Name+"}", url.PathEscape(args[i]), 1)
	}
	built.request.Path = path
	if err := inputs.fillQueryAndHeaders(&built.request); err != nil {
		return built, err
	}
	if op.HasField("header", "Idempotency-Key") && built.request.Headers["Idempotency-Key"] == "" {
		built.request.Headers["Idempotency-Key"] = rand.Text()
	}
	if op.ContentType == "" {
		return built, nil
	}
	body, err := inputs.body(a.input)
	if err != nil {
		return built, err
	}
	built.body = body
	schema, err := catalog.RequestSchema(op.ID)
	if err != nil {
		return built, err
	}
	if problems := validate.Body(schema, withoutUploads(op, body)); len(problems) > 0 {
		return built, exit.Input(strings.Join(problems, "\n       "), "See `omnidim "+op.Command+" --help`. Nothing was sent.")
	}
	built.request.Body, built.request.ContentType, err = encode(op, body)
	return built, err
}

func withoutUploads(op catalog.Operation, body map[string]any) map[string]any {
	copied := maps.Clone(body)
	for _, field := range op.FieldsIn("body") {
		if _, sent := copied[field.Name]; sent && field.Binary {
			copied[field.Name] = ""
		}
	}
	return copied
}

func (a *app) run(ctx context.Context, c call) ([]byte, error) {
	if a.dryRun {
		return nil, a.showRequest(c)
	}
	client, err := a.client()
	if err != nil {
		return nil, err
	}
	if c.op.Deletes() {
		if err := a.confirmDelete(c); err != nil {
			return nil, err
		}
	}
	answer, err := client.Do(ctx, c.request)
	if key := c.request.Headers["Idempotency-Key"]; err != nil && key != "" {
		failure := *exit.From(err)
		if failure.RequestID == "" && failure.Code == exit.APIError {
			failure.Hint = "To try again without doing it twice, add --idempotency-key " + key
		}
		return nil, &failure
	}
	return answer, err
}

func (a *app) showRequest(c call) error {
	base, err := api.BaseURL()
	if err != nil {
		return err
	}
	full := base + c.request.Path
	if len(c.request.Query) > 0 {
		full += "?" + c.request.Query.Encode()
	}
	shown := map[string]any{"method": c.op.Method, "url": full}
	if c.body != nil {
		shown["body"] = hideSecrets(c.op, c.body)
	}
	a.note("Dry run: nothing was sent.")
	return a.printJSON(shown)
}

func hideSecrets(op catalog.Operation, body map[string]any) map[string]any {
	shown := maps.Clone(body)
	for _, field := range op.FieldsIn("body") {
		if _, sent := shown[field.Name]; !sent {
			continue
		}
		if field.Secret {
			shown[field.Name] = "(hidden)"
		} else if field.Base64 || field.Binary {
			shown[field.Name] = "(file)"
		}
	}
	if schema, err := catalog.RequestSchema(op.ID); err == nil {
		return hideNested(schema, shown).(map[string]any)
	}
	return shown
}

func hideNested(schema *catalog.Schema, value any) any {
	if schema.Format == "password" && value != nil {
		return "(hidden)"
	}
	for _, choice := range schema.AnyOf {
		value = hideNested(choice, value)
	}
	switch inner := value.(type) {
	case map[string]any:
		copied := maps.Clone(inner)
		for name, property := range schema.Properties {
			if found, ok := copied[name]; ok {
				copied[name] = hideNested(property, found)
			}
		}
		return copied
	case []any:
		if schema.Items == nil {
			return inner
		}
		copied := slices.Clone(inner)
		for i := range copied {
			copied[i] = hideNested(schema.Items, copied[i])
		}
		return copied
	}
	return value
}

func (a *app) confirmDelete(c call) error {
	if a.yes {
		return nil
	}
	if !a.Interactive {
		return &exit.Error{Code: exit.NeedsConfirmation, Message: "--yes is required to delete when no one is there to ask", Hint: "Nothing was sent."}
	}
	a.note("%s", c.op.Title)
	a.describe(c)
	answer, err := a.ask("This cannot be undone. Go ahead? [y/N] ")
	if err != nil {
		return err
	}
	if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		return &exit.Error{Code: exit.NeedsConfirmation, Message: "stopped. Nothing was sent."}
	}
	return nil
}

func (a *app) describe(c call) {
	for i, field := range c.op.FieldsIn("path") {
		a.note("  %s: %s", flagName(field.Name), c.target[i])
	}
	shown := hideSecrets(c.op, c.body)
	for _, name := range slices.Sorted(maps.Keys(shown)) {
		switch value := shown[name].(type) {
		case []any:
			a.note("  %s: %d", flagName(name), len(value))
		case map[string]any:
			raw, _ := json.Marshal(value)
			a.note("  %s: %s", flagName(name), shorten(safe(string(raw)), 200))
		default:
			a.note("  %s: %s", flagName(name), shorten(safe(fmt.Sprint(value)), 200))
		}
	}
}
