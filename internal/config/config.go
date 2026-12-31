// Package config loads the settings: where it listens, who may talk to it, the fixed
// voice commands it runs directly and how it hands everything else to Claude.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Command is a fixed voice command: when an utterance matches one of its phrases, Run is
// executed (or the named builtin) and Reply is spoken.
type Command struct {
	Name       string   `json:"name"`
	Help       string   `json:"help,omitempty"`
	Phrases    []string `json:"phrases"`
	Run        []string `json:"run,omitempty"`
	Builtin    string   `json:"builtin,omitempty"` // "machines" or "jobs"
	Reply      string   `json:"reply,omitempty"`
	Confirm    bool     `json:"confirm,omitempty"`
	TimeoutSec int      `json:"timeout_sec,omitempty"`
}

// Claude is how free-form requests are handed to the Claude Code CLI.
type Claude struct {
	Bin          string   `json:"bin"`
	Args         []string `json:"args,omitempty"`
	Cwd          string   `json:"cwd,omitempty"`
	SystemPrompt string   `json:"system_prompt,omitempty"`
	TimeoutMin   int      `json:"timeout_min,omitempty"`
	SyncWaitSec  int      `json:"sync_wait_sec,omitempty"`
}

// Notify announces finished background work on a speaker (Voice Monkey v3).
type Notify struct {
	VoiceMonkeyToken string `json:"voicemonkey_token,omitempty"`
	Device           string `json:"device,omitempty"`
	Language         string `json:"language,omitempty"`
}

// Messaging holds the skill's Alexa Skill Messaging client credentials (console:
// Build > Permissions). With them, finished background jobs become Echo reminders.
type Messaging struct {
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	APIEndpoint  string `json:"api_endpoint,omitempty"`
}

// DefaultName is used until the person chooses another.
const DefaultName = "Nina"

// What the assistant can do. Each one can be turned off.
const (
	SkillNetflix  = "netflix"
	SkillYouTube  = "youtube"
	SkillCommands = "commands" // the person's own commands
	SkillClaude   = "claude"   // questions and tasks of any other kind
)

var AllSkills = []string{SkillNetflix, SkillYouTube, SkillCommands, SkillClaude}

// Has says whether a skill is on.
func (c *Config) Has(skill string) bool {
	return len(c.Skills) == 0 || slices.Contains(c.Skills, skill)
}

var (
	reName = regexp.MustCompile(`^[\p{L}]+(?:[ .'][\p{L}]+)*\.?$`)
	// Words Alexa keeps for itself or that start another request.
	reserved = []string{"alexa", "echo", "amazon", "computer", "ziggy", "skill", "app", "abre", "abrir", "inicia", "dile", "pide", "pregunta"}
)

// CheckName follows Alexa's rules for the name that opens a skill.
func CheckName(name string) error {
	if n := len([]rune(name)); n < 2 || n > 50 || !reName.MatchString(name) {
		return fmt.Errorf("el nombre %q no sirve: usa solo letras y espacios, sin números", name)
	}
	for _, w := range strings.Fields(strings.ToLower(name)) {
		if slices.Contains(reserved, w) {
			return fmt.Errorf("el nombre %q no sirve: Alexa reserva la palabra %q", name, w)
		}
	}
	return nil
}

// Watch is how Netflix and YouTube are driven.
type Watch struct {
	BrowserPort int    `json:"browser_port,omitempty"` // DevTools port of the browser
	Browser     string `json:"browser,omitempty"`      // executable; empty: look for one
	Profile     string `json:"netflix_profile,omitempty"`
	Country     string `json:"country,omitempty"` // two letters, e.g. "PE"
	Accent      string `json:"accent,omitempty"`  // e.g. "español peruano"
	Model       string `json:"model,omitempty"`   // the small model that understands orders
	// OnPlay runs each time something is asked to play, e.g. to turn the screen on.
	OnPlay []string `json:"on_play,omitempty"`
}

type Config struct {
	Name         string    `json:"name"`              // how the assistant is called
	Aliases      []string  `json:"aliases,omitempty"` // other ways Alexa may write the name
	Skills       []string  `json:"skills,omitempty"`  // what it can do; empty: everything
	Listen       string    `json:"listen"`
	Voice        string    `json:"voice,omitempty"` // Alexa SSML voice name, e.g. "Miguel"; empty: Alexa's own
	SkillID      string    `json:"skill_id"`
	AllowedUsers []string  `json:"allowed_users"`
	StateDir     string    `json:"state_dir,omitempty"`
	SkipVerify   bool      `json:"skip_verify,omitempty"` // local testing only
	Commands     []Command `json:"commands"`
	Watch        Watch     `json:"watch"`
	Tunnel       []string  `json:"tunnel,omitempty"` // command kept running next to the server, e.g. ngrok
	Claude       Claude    `json:"claude"`
	Notify       Notify    `json:"notify"`
	Messaging    Messaging `json:"messaging"`
}

const defaultSystemPrompt = "Eres {{NAME}}, el asistente personal del usuario, y te llega una orden dictada por voz " +
	"a través de su Echo. Hazla sin preguntar. Tu respuesta final se lee en voz alta: en español, " +
	"una frase corta y natural, como un mayordomo eficiente; di lo que hiciste o la respuesta, " +
	"sin preámbulos ni ofrecimientos, sin markdown, listas, código ni URLs."

var countryRe = regexp.MustCompile(`^[A-Za-z]{2}$`)

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

// DefaultPath is ~/.config/echo-dot-custom/config.json on Linux (or $EDC_CONFIG).
func DefaultPath() string {
	if p := os.Getenv("EDC_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "echo-dot-custom", "config.json")
}

// Load reads and validates a config file, filling defaults.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.fill()
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

func (c *Config) fill() {
	if c.Name == "" {
		c.Name = DefaultName
	}
	if c.Watch.BrowserPort == 0 {
		c.Watch.BrowserPort = 9222
	}
	if c.Watch.Accent == "" {
		c.Watch.Accent = "español latino"
	}
	if c.Watch.Model == "" {
		c.Watch.Model = "haiku"
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:7474"
	}
	if c.StateDir == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			dir = os.TempDir()
		}
		c.StateDir = filepath.Join(dir, "echo-dot-custom")
	}
	if c.Claude.Bin == "" {
		c.Claude.Bin = "claude"
	}
	if c.Claude.SystemPrompt == "" {
		c.Claude.SystemPrompt = defaultSystemPrompt
	}
	c.Claude.SystemPrompt = strings.ReplaceAll(c.Claude.SystemPrompt, "{{NAME}}", c.Name)
	if c.Claude.TimeoutMin <= 0 {
		c.Claude.TimeoutMin = 30
	}
	if c.Claude.SyncWaitSec <= 0 {
		c.Claude.SyncWaitSec = 7
	}
	if c.Notify.Language == "" {
		c.Notify.Language = "es-US"
	}
	for i := range c.Commands {
		if c.Commands[i].TimeoutSec <= 0 {
			c.Commands[i].TimeoutSec = 30
		}
	}
}

// Validate rejects configs that would make commands ambiguous or unrunnable.
func (c *Config) Validate() error {
	seen := map[string]bool{}
	for _, cmd := range c.Commands {
		if !nameRe.MatchString(cmd.Name) {
			return fmt.Errorf("command name %q: use lowercase letters, digits and _", cmd.Name)
		}
		if seen[cmd.Name] {
			return fmt.Errorf("command %q defined twice", cmd.Name)
		}
		seen[cmd.Name] = true
		if len(cmd.Phrases) == 0 {
			return fmt.Errorf("command %q has no phrases", cmd.Name)
		}
		switch {
		case cmd.Builtin != "" && len(cmd.Run) > 0:
			return fmt.Errorf("command %q: set run or builtin, not both", cmd.Name)
		case cmd.Builtin == "" && len(cmd.Run) == 0:
			return fmt.Errorf("command %q: needs run or builtin", cmd.Name)
		case cmd.Builtin != "" && cmd.Builtin != "machines" && cmd.Builtin != "jobs":
			return fmt.Errorf("command %q: unknown builtin %q", cmd.Name, cmd.Builtin)
		}
	}
	if err := CheckName(c.Name); err != nil {
		return err
	}
	for _, s := range c.Skills {
		if !slices.Contains(AllSkills, s) {
			return fmt.Errorf("unknown skill %q: use %s", s, strings.Join(AllSkills, ", "))
		}
	}
	if c.Watch.Country != "" && !countryRe.MatchString(c.Watch.Country) {
		return fmt.Errorf("watch.country %q: use two letters, such as PE", c.Watch.Country)
	}
	if p := c.Watch.BrowserPort; p < 1 || p > 65535 {
		return fmt.Errorf("watch.browser_port %d is not a port", p)
	}
	if !c.SkipVerify && c.SkillID == "" {
		return errors.New("skill_id is empty (set it, or skip_verify for local tests)")
	}
	return nil
}

// Find returns the command with that name.
func (c *Config) Find(name string) *Command {
	for i := range c.Commands {
		if c.Commands[i].Name == name {
			return &c.Commands[i]
		}
	}
	return nil
}

// Allowed reports whether an Alexa user id may give orders.
func (c *Config) Allowed(userID string) bool {
	for _, u := range c.AllowedUsers {
		if u == userID {
			return true
		}
	}
	return false
}

// Read returns the file as it is, without defaults, to change it and save it again.
func Read(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

// Edit changes the file on disk, keeping what the running program filled in out of it.
func Edit(path string, f func(*Config)) error {
	c, err := Read(path)
	if err != nil {
		return err
	}
	f(c)
	return Save(path, c)
}

// Save writes the settings so that only their owner can read them.
func Save(path string, c *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
