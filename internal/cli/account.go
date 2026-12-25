package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Omnidim/omnidim-cli/internal/api"
	"github.com/Omnidim/omnidim-cli/internal/credentials"
	"github.com/Omnidim/omnidim-cli/internal/exit"
	"github.com/Omnidim/omnidim-cli/internal/version"
)

const keyPage = "https://omnidim.io/api-management"

type account struct {
	Organization struct {
		Name string `json:"name"`
	} `json:"organization"`
	Balance struct {
		Amount   json.Number `json:"amount"`
		Currency string      `json:"currency"`
	} `json:"balance"`
	Minutes *float64 `json:"estimated_minutes_remaining"`
}

func (a account) balance() string {
	amount, _ := a.Balance.Amount.Float64()
	text := fmt.Sprintf("%.2f %s", amount, safe(a.Balance.Currency))
	if a.Minutes != nil {
		text += fmt.Sprintf(", about %.0f minutes of calls", *a.Minutes)
	}
	return text
}

func (a *app) fetch(ctx context.Context, client *api.Client, operationID string, query url.Values, into any) error {
	op, ok := a.catalog.Find(operationID)
	if !ok {
		return fmt.Errorf("this version has no %s operation", operationID)
	}
	raw, err := client.Do(ctx, api.Request{Method: op.Method, Path: op.Path, Query: query, ReadOnly: true})
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	return decoder.Decode(into)
}

func (a *app) fetchAccount(ctx context.Context, client *api.Client) (account, error) {
	var found account
	err := a.fetch(ctx, client, "getAccountBalance", nil, &found)
	return found, err
}

func (a *app) login() *cobra.Command {
	return &cobra.Command{
		Use: "login", Short: "Sign in with an API key",
		Long: "Sign in with an API key. Get one at " + keyPage + ".\n\nIn a script, pipe the key in, or set " + credentials.EnvironmentVariable + " instead.",
		Args: noValues,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if a.dryRun {
				return exit.Input("login cannot do a dry run", "See the account you are signed in to with `omnidim status`.")
			}
			found, err := a.signIn(cmd.Context())
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(map[string]any{"signed_in": true, "organization": found.Organization.Name})
			}
			a.note("Signed in%s.", toOrganization(found))
			if _, ok := credentials.Environment(); ok {
				a.note("Note: %s is also set, and it is used first. Unset it to use this sign-in.", credentials.EnvironmentVariable)
			}
			a.note("Next: omnidim setup agent")
			return nil
		},
	}
}

const keyTries = 3

func (a *app) signIn(ctx context.Context) (account, error) {
	if a.Interactive {
		a.note("Get your key at %s", keyPage)
	}
	for try := 1; ; try++ {
		found, err := a.tryKey(ctx)
		if err == nil || !a.Interactive || try == keyTries || exit.From(err).Code != exit.NotSignedIn {
			return found, err
		}
		a.note("That key was not accepted. Copy it again and paste it here.")
	}
}

func (a *app) tryKey(ctx context.Context) (account, error) {
	value, err := a.readKey(ctx)
	if err != nil {
		return account{}, err
	}
	client, err := api.New(value)
	if err != nil {
		return account{}, err
	}
	found, err := a.checkKey(ctx, client)
	if err != nil {
		failure := *exit.From(err)
		if failure.Code == exit.NotSignedIn {
			failure.Message, failure.Hint = "that API key was not accepted. Nothing was saved.", "Copy the key again from "+keyPage+"."
		}
		return found, &failure
	}
	if _, err := credentials.Save(value); err != nil {
		return found, fmt.Errorf("save the sign-in: %w", err)
	}
	return found, nil
}

func toOrganization(found account) string {
	if found.Organization.Name == "" {
		return ""
	}
	return " to " + safe(found.Organization.Name)
}

func (a *app) readKey(ctx context.Context) (string, error) {
	var value string
	var err error
	if a.Interactive {
		fmt.Fprint(a.Err, "API key: ")
		value, err = a.typeKey(ctx)
	} else {
		value, err = a.readLine()
	}
	if ctx.Err() != nil || (a.Interactive && err != nil && exit.From(err).Code == exit.Interrupted) {
		return "", exit.Stopped()
	}
	value = strings.TrimSpace(value)
	if err != nil || value == "" {
		return "", exit.Input("no API key given", "Get one at "+keyPage+", then run `omnidim login` in a terminal.")
	}
	if !couldBeKey(value) {
		return "", exit.Input("that does not look like an API key", "Copy it again from "+keyPage+".")
	}
	return value, nil
}

func couldBeKey(value string) bool {
	return !strings.ContainsFunc(value, func(r rune) bool { return r <= ' ' || r > '~' })
}

func (a *app) checkKey(ctx context.Context, client *api.Client) (account, error) {
	found, err := a.fetchAccount(ctx, client)
	if err == nil || exit.From(err).Code == exit.NotSignedIn {
		return found, err
	}
	var agents any
	return account{}, a.fetch(ctx, client, "listAgents", url.Values{"pagesize": {"1"}}, &agents)
}

func (a *app) logout() *cobra.Command {
	return &cobra.Command{Use: "logout", Short: "Remove the saved API key from this computer", Args: noValues, RunE: func(*cobra.Command, []string) error {
		if a.dryRun {
			return a.showLogout()
		}
		removed, err := credentials.Delete()
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(map[string]any{"removed": removed})
		}
		if !removed {
			a.note("No sign-in was saved.")
			return nil
		}
		a.note("Signed out. The key still works until you delete it at %s", keyPage)
		return nil
	}}
}

func (a *app) status() *cobra.Command {
	return &cobra.Command{Use: "status", Short: "Show the account you are signed in to and its balance", Args: noValues, RunE: func(cmd *cobra.Command, _ []string) error {
		if a.dryRun {
			return exit.Input("status cannot do a dry run", "It only reads your account, so it is safe to run.")
		}
		client, err := a.client()
		if err != nil {
			return err
		}
		key, _, err := credentials.Current()
		if err != nil {
			return err
		}
		found, err := a.fetchAccount(cmd.Context(), client)
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(map[string]any{"organization": found.Organization.Name, "balance": found.Balance.Amount, "currency": found.Balance.Currency, "minutes": found.Minutes, "key": key.Masked(), "key_source": key.Source})
		}
		fmt.Fprintf(a.Out, "Account:  %s\nBalance:  %s\nKey:      %s, from %s\n", safe(found.Organization.Name), found.balance(), key.Masked(), key.Source)
		return nil
	}}
}

func (a *app) doctor() *cobra.Command {
	return &cobra.Command{Use: "doctor", Short: "Find what is wrong with your setup", Args: noValues, RunE: func(cmd *cobra.Command, _ []string) error {
		if a.dryRun {
			return exit.Input("doctor cannot do a dry run", "It only reads your account, so it is safe to run.")
		}
		base, err := api.BaseURL()
		if err != nil {
			return err
		}
		environment, hasEnvironment := credentials.Environment()
		saved, hasSaved, err := credentials.Saved()
		if err != nil {
			return err
		}
		type check struct {
			Name    string `json:"name"`
			OK      bool   `json:"ok"`
			Detail  string `json:"detail"`
			code    exit.Code
			present bool
		}
		test := func(name string, key credentials.Key, present bool) check {
			if !present {
				return check{Name: name, Detail: "not set"}
			}
			client, err := api.New(key.Value)
			if err == nil {
				_, err = a.checkKey(cmd.Context(), client)
			}
			if err != nil {
				failure := exit.From(err)
				return check{Name: name, Detail: key.Masked() + ": " + failure.Message, code: failure.Code, present: true}
			}
			return check{Name: name, OK: true, Detail: key.Masked() + " works", present: true}
		}
		first := test(credentials.EnvironmentVariable, environment, hasEnvironment)
		second := test("saved sign-in", saved, hasSaved)
		used := second
		if first.present {
			used = first
		}
		advice := ""
		switch {
		case used.OK:
		case !used.present:
			advice = "Run `omnidim login`."
		case used.code != exit.NotSignedIn:
			advice = "The API could not be reached or did not answer. Check your connection."
		case first.present && second.OK:
			advice = "Your saved sign-in works, but " + credentials.EnvironmentVariable + " is used first and is not accepted. Remove it from your shell settings."
		case first.present:
			advice = "Replace " + credentials.EnvironmentVariable + " with a key from " + keyPage + "."
		default:
			advice = "Run `omnidim login` with a new key from " + keyPage + "."
		}
		if a.json {
			err = a.printJSON(map[string]any{"ok": used.OK, "version": version.Version, "api": base, "api_definition": a.catalog.SpecSHA256[:min(12, len(a.catalog.SpecSHA256))], "checks": []check{first, second}, "advice": advice})
		} else {
			fmt.Fprintf(a.Out, "omnidim %s on %s %s\nAPI: %s\n", version.Version, runtime.GOOS, runtime.GOARCH, base)
			for _, result := range []check{first, second} {
				mark := "ok     "
				if !result.OK {
					mark = "problem"
				}
				if !result.present {
					mark = "-      "
				}
				fmt.Fprintf(a.Out, "%s  %s: %s\n", mark, result.Name, safe(result.Detail))
			}
		}
		if err != nil || used.OK {
			return err
		}
		code := used.code
		if code == 0 {
			code = exit.NotSignedIn
		}
		return &exit.Error{Code: code, Message: "the CLI cannot reach your account", Hint: advice}
	}}
}

func noValues(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	return exit.Input(fmt.Sprintf("`%s` takes no value, but got %q", cmd.CommandPath(), args[0]), "")
}

func (a *app) showLogout() error {
	path, err := credentials.Path()
	if err != nil {
		return err
	}
	_, err = os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	saved := err == nil
	if a.json {
		return a.printJSON(map[string]any{"would_remove": saved})
	}
	if !saved {
		a.note("No sign-in was saved.")
		return nil
	}
	a.note("Would remove the saved API key from this computer.")
	return nil
}
