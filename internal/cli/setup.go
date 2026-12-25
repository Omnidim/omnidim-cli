package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Omnidim/omnidim-cli/internal/exit"
)

const mcpURL = "https://mcp.omnidim.io/mcp"

type codingAgent struct {
	id, name string
	found    func() bool
	install  func() error
}

func codingAgents() []codingAgent {
	home, _ := os.UserHomeDir()
	cursor := filepath.Join(home, ".cursor")
	return []codingAgent{
		{"claude", "Claude Code", onPath("claude"), func() error {
			if err := runTool("claude", "plugin", "marketplace", "add", "Omnidim/skills"); err != nil {
				return err
			}
			return runTool("claude", "plugin", "install", "omnidim@omnidim")
		}},
		{"codex", "Codex", onPath("codex"), func() error { return runTool("codex", "mcp", "add", "omnidim", "--url", mcpURL) }},
		{"cursor", "Cursor", func() bool { _, err := os.Stat(cursor); return err == nil }, func() error {
			return addServer(filepath.Join(cursor, "mcp.json"))
		}},
	}
}

func (a *app) setup() *cobra.Command {
	parent := &cobra.Command{Use: "setup", Short: "Connect your coding agent to OmniDimension", Args: unknownSubcommand, RunE: showHelp}
	parent.AddCommand(&cobra.Command{
		Use: "agent [claude|codex|cursor]", Short: "Add OmniDimension to Claude Code, Codex or Cursor",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 1 {
				return exit.Input("name one coding agent, or none for every one found", "")
			}
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error {
			var chosen []codingAgent
			for _, agent := range codingAgents() {
				if (len(args) == 1 && args[0] == agent.id) || (len(args) == 0 && agent.found()) {
					chosen = append(chosen, agent)
				}
			}
			if len(chosen) == 0 && len(args) == 1 {
				return exit.Input(fmt.Sprintf("unknown coding agent %q", args[0]), "Use claude, codex or cursor.")
			}
			if len(chosen) == 0 {
				return exit.Input("no coding agent found on this computer", "Install Claude Code, Codex or Cursor first.")
			}
			results := map[string]string{}
			var failed []string
			for _, agent := range chosen {
				if a.dryRun {
					results[agent.id] = "would add"
					a.note("Would add OmniDimension to %s", agent.name)
					continue
				}
				err := agent.install()
				if errors.Is(err, errAlreadyThere) {
					results[agent.id] = err.Error()
					a.note("%s already has an omnidim server, so it was left as it is. To replace it, remove it there and run this again.", agent.name)
					continue
				}
				if err != nil {
					results[agent.id] = err.Error()
					failed = append(failed, agent.name+": "+err.Error())
					continue
				}
				results[agent.id] = "added"
				a.note("Added OmniDimension to %s. Restart it, then sign in when it asks.", agent.name)
			}
			if a.json {
				if err := a.printJSON(results); err != nil {
					return err
				}
			}
			if len(failed) > 0 {
				return errors.New(strings.Join(failed, "\n"))
			}
			return nil
		},
	})
	return parent
}

func onPath(name string) func() bool {
	return func() bool { _, err := exec.LookPath(name); return err == nil }
}

func runTool(name string, args ...string) error {
	output, err := exec.Command(name, args...).CombinedOutput()
	if err == nil {
		return nil
	}
	detail := strings.TrimSpace(string(output))
	if detail == "" {
		detail = err.Error()
	}
	return fmt.Errorf("`%s %s` failed: %s", name, strings.Join(args, " "), safe(shorten(detail, 300)))
}

var errAlreadyThere = errors.New("already there")

func addServer(path string) error {
	config := map[string]any{}
	mode := fs.FileMode(0o600)
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &config); err != nil {
			return fmt.Errorf("%s is not valid JSON, so it was left as it is: %w", path, err)
		}
		if info, err := os.Stat(path); err == nil {
			mode = info.Mode().Perm()
		}
	}
	if config == nil {
		config = map[string]any{}
	}
	servers, ok := config["mcpServers"].(map[string]any)
	if !ok {
		if config["mcpServers"] != nil {
			return fmt.Errorf("%s has an unexpected mcpServers value, so it was left as it is", path)
		}
		servers = map[string]any{}
	}
	if _, exists := servers["omnidim"]; exists {
		return errAlreadyThere
	}
	servers["omnidim"] = map[string]any{"url": mcpURL}
	config["mcpServers"] = servers
	updated, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(updated, '\n'), mode)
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
