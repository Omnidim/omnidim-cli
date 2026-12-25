package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Omnidim/omnidim-cli/internal/exit"
	"github.com/Omnidim/omnidim-cli/internal/files"
)

const (
	mcpURL       = "https://mcp.omnidim.io/mcp"
	sharedSkills = "skills"
	skillsRepo   = "Omnidim/skills"
	skillsURL    = "https://github.com/" + skillsRepo
)

var installLimit = 3 * time.Minute

var errAlreadyThere = errors.New("already there")

type codingAgent struct {
	id, name    string
	program     string
	folder      string
	runIn       string
	commands    [][]string
	config      *serverConfig
	signIn      string
	onlyByName  bool
	needsSkills bool
}

type serverConfig struct {
	path  string
	key   string
	entry map[string]any
}

func codingAgents() []codingAgent {
	home, _ := os.UserHomeDir()
	settings, _ := os.UserConfigDir()
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && settings == "" {
		settings = filepath.Join(home, ".config")
	}
	openCode := os.Getenv("XDG_CONFIG_HOME")
	if openCode == "" {
		openCode = filepath.Join(home, ".config")
	}
	cursor := filepath.Join(home, ".cursor")
	windsurf := filepath.Join(home, ".codeium", "windsurf")
	code := filepath.Join(settings, "Code")
	return []codingAgent{
		{
			id: "claude", name: "Claude Code", program: "claude",
			commands: [][]string{{"claude", "plugin", "marketplace", "add", skillsRepo}, {"claude", "plugin", "install", "omnidim@omnidim"}},
			signIn:   "run /mcp and choose omnidim",
		},
		{
			id: "codex", name: "Codex", program: "codex",
			commands: [][]string{{"codex", "plugin", "marketplace", "add", skillsRepo}, {"codex", "plugin", "add", "omnidim@omnidim"}},
			signIn:   "codex mcp login omnidim",
		},
		{
			id: "gemini", name: "Gemini CLI", program: "gemini",
			commands: [][]string{{"gemini", "extensions", "install", skillsURL, "--consent"}},
			signIn:   "run /mcp auth omnidim",
		},
		{
			id: "grok", name: "Grok Build", program: "grok",
			commands: [][]string{{"grok", "plugin", "install", skillsURL, "--trust"}},
			signIn:   "grok mcp login omnidim",
		},
		{
			id: "hermes", name: "Hermes Agent", program: "hermes",
			commands: [][]string{{"hermes", "plugins", "install", skillsRepo}, {"hermes", "plugins", "enable", "omnidim"}},
			signIn:   `ask it to "connect to OmniDimension"`,
		},
		{
			id: "opencode", name: "OpenCode", needsSkills: true, program: "opencode",
			runIn:    filepath.Join(openCode, "opencode"),
			commands: [][]string{{"opencode", "mcp", "add", "omnidim", "--url", mcpURL}},
			signIn:   "opencode mcp auth omnidim",
		},
		{
			id: "cursor", name: "Cursor", needsSkills: true, folder: cursor,
			config: &serverConfig{filepath.Join(cursor, "mcp.json"), "mcpServers", map[string]any{"url": mcpURL}},
			signIn: "restart it, then sign in when it asks",
		},
		{
			id: "windsurf", name: "Windsurf", needsSkills: true, folder: windsurf,
			config: &serverConfig{filepath.Join(windsurf, "mcp_config.json"), "mcpServers", map[string]any{"serverUrl": mcpURL}},
			signIn: "restart it, then sign in when it asks",
		},
		{
			id: "vscode", name: "VS Code", needsSkills: true, folder: code,
			config: &serverConfig{filepath.Join(code, "User", "mcp.json"), "servers", map[string]any{"type": "http", "url": mcpURL}},
			signIn: "restart it, then sign in when it asks",
		},
		{
			id: sharedSkills, name: "the shared skills folder", program: "npx", onlyByName: true,
			commands: [][]string{{"npx", "-y", "skills", "add", skillsRepo, "--skill", "*", "-a", "universal", "-g", "-y"}},
			signIn:   `ask your agent to "connect to OmniDimension"`,
		},
	}
}

func withSharedSkills(agents []codingAgent) (all []codingAgent, missing bool) {
	if !slices.ContainsFunc(agents, func(agent codingAgent) bool { return agent.needsSkills }) {
		return agents, false
	}
	for _, agent := range codingAgents() {
		if agent.id == sharedSkills && agent.found() {
			return append(slices.Clone(agents), agent), false
		}
	}
	return agents, true
}

func (agent codingAgent) found() bool {
	if agent.program != "" {
		_, err := exec.LookPath(agent.program)
		return err == nil
	}
	_, err := os.Stat(agent.folder)
	return err == nil
}

func (agent codingAgent) install(ctx context.Context) error {
	if agent.config != nil {
		return agent.config.add()
	}
	if agent.runIn != "" {
		if err := os.MkdirAll(agent.runIn, 0o755); err != nil {
			return err
		}
	}
	if agent.hasServer() {
		return errAlreadyThere
	}
	limited, cancel := context.WithTimeout(ctx, installLimit)
	defer cancel()
	var there error
	for _, words := range agent.commands {
		command := exec.CommandContext(limited, words[0], words[1:]...)
		command.Dir, command.WaitDelay = agent.runIn, 2*time.Second
		output, err := command.CombinedOutput()
		if err == nil {
			continue
		}
		if ctx.Err() != nil {
			return exit.Stopped()
		}
		if limited.Err() != nil {
			return fmt.Errorf("`%s` took longer than %s", strings.Join(words, " "), installLimit)
		}
		detail := strings.TrimSpace(string(output))
		if strings.Contains(detail, "already installed") || strings.Contains(detail, "'omnidim' already exists") {
			there = errAlreadyThere
			continue
		}
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("`%s` failed: %s", strings.Join(words, " "), safe(shorten(detail, 300)))
	}
	return there
}

var openCodeServer = regexp.MustCompile(`"omnidim"\s*:\s*\{`)

func (agent codingAgent) hasServer() bool {
	if agent.runIn == "" {
		return false
	}
	files, _ := filepath.Glob(filepath.Join(agent.runIn, "opencode.json*"))
	for _, file := range files {
		if raw, err := os.ReadFile(file); err == nil && openCodeServer.Match(raw) {
			return true
		}
	}
	return false
}

func (c serverConfig) add() error {
	config := map[string]any{}
	mode := fs.FileMode(0o600)
	raw, err := os.ReadFile(c.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &config); err != nil {
			return fmt.Errorf("%s is not plain JSON, so it was left as it is: %w", c.path, err)
		}
		if info, err := os.Stat(c.path); err == nil {
			mode = info.Mode().Perm()
		}
	}
	if config == nil {
		config = map[string]any{}
	}
	servers, ok := config[c.key].(map[string]any)
	if !ok {
		if config[c.key] != nil {
			return fmt.Errorf("%s has an unexpected %s value, so it was left as it is", c.path, c.key)
		}
		servers = map[string]any{}
	}
	if _, exists := servers["omnidim"]; exists {
		return errAlreadyThere
	}
	servers["omnidim"] = c.entry
	config[c.key] = servers
	updated, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	return files.Replace(c.path, append(updated, '\n'), mode)
}
