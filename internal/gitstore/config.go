package gitstore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"wire/internal/model"
)

const (
	// ConfigFile is the optional repository-local git snapshot policy file.
	// It lives at the history repository root and can be committed so clones
	// share the same include/exclude policy.
	ConfigFile = "wire-git.json"
)

// DefaultExcludeGroups is the built-in exclusion policy for new snapshots:
// constantly changing runtime data (process table, sockets and open file
// descriptors) is not stored unless a config enables it.
var DefaultExcludeGroups = []string{
	model.GroupProcesses,
	model.GroupOpenFiles,
	model.GroupSockets,
}

// Config is the JSON schema for ~/.config/wire/git.json and the repository's
// wire-git.json. Include is an optional explicit whitelist of subsystems to
// store (it supersedes the built-in volatile defaults); Exclude always removes
// subsystems; Defaults controls whether the built-in volatile exclusions apply
// when Include is empty; GitDir is an optional default history repository
// path (used by CLI save operations when --git-dir/--output is omitted; global
// config only); GitBranch is an optional default branch (the special value
// HOSTNAME uses the system FQDN); ExtraCommands is an optional inline list of
// shell commands captured into extras/ on git-format writes. Fields omitted by
// a repository config inherit from the global config.
type Config struct {
	Include       []string `json:"include,omitempty"`
	Exclude       []string `json:"exclude,omitempty"`
	Defaults      *bool    `json:"defaults,omitempty"`
	GitDir        string   `json:"git_dir,omitempty"`
	GitBranch     string   `json:"git_branch,omitempty"`
	ExtraCommands []string `json:"extra_commands,omitempty"`

	includeSet       bool
	excludeSet       bool
	gitDirSet        bool
	gitBranchSet     bool
	extraCommandsSet bool
}

// UnmarshalJSON distinguishes omitted fields from explicit empty arrays so a
// repository config can clear an inherited global include/exclude list.
func (c *Config) UnmarshalJSON(data []byte) error {
	var aux struct {
		Include       *[]string `json:"include"`
		Exclude       *[]string `json:"exclude"`
		Defaults      *bool     `json:"defaults"`
		GitDir        *string   `json:"git_dir"`
		GitBranch     *string   `json:"git_branch"`
		ExtraCommands *[]string `json:"extra_commands"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&aux); err != nil {
		return err
	}
	c.Include = nil
	c.Exclude = nil
	c.Defaults = nil
	c.GitDir = ""
	c.GitBranch = ""
	c.ExtraCommands = nil
	c.includeSet = aux.Include != nil
	c.excludeSet = aux.Exclude != nil
	c.gitDirSet = aux.GitDir != nil
	c.gitBranchSet = aux.GitBranch != nil
	c.extraCommandsSet = aux.ExtraCommands != nil
	if aux.Include != nil {
		c.Include = append([]string(nil), (*aux.Include)...)
	}
	if aux.Exclude != nil {
		c.Exclude = append([]string(nil), (*aux.Exclude)...)
	}
	if aux.Defaults != nil {
		v := *aux.Defaults
		c.Defaults = &v
	}
	if aux.GitDir != nil {
		c.GitDir = strings.TrimSpace(*aux.GitDir)
	}
	if aux.GitBranch != nil {
		c.GitBranch = strings.TrimSpace(*aux.GitBranch)
	}
	if aux.ExtraCommands != nil {
		c.ExtraCommands = append([]string(nil), (*aux.ExtraCommands)...)
	}
	return nil
}

// GlobalConfigPath returns $XDG_CONFIG_HOME/wire/git.json (or the platform
// equivalent from os.UserConfigDir), or "" when no config directory is known.
func GlobalConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "wire", "git.json")
}

// LoadGlobalConfig loads the user-wide git snapshot config. Missing files are
// not an error (only reports false).
func LoadGlobalConfig() (Config, bool, error) {
	path := GlobalConfigPath()
	if path == "" {
		return Config{}, false, nil
	}
	return LoadConfigFile(path)
}

// LoadConfigFile loads one JSON config file. It returns found=false when the
// file does not exist and an error for malformed JSON or unknown fields.
func LoadConfigFile(path string) (Config, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Config{}, false, nil
		}
		return Config{}, false, err
	}
	cfg, err := parseConfig(data, path)
	if err != nil {
		return Config{}, true, err
	}
	return cfg, true, nil
}

func parseConfig(data []byte, source string) (Config, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", source, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("multiple JSON values")
		}
		return Config{}, fmt.Errorf("parse %s: %w", source, err)
	}
	return cfg, nil
}

// LoadRepoConfig loads the history repository's wire-git.json from its working
// tree, falling back to HEAD:wire-git.json for bare repositories. Missing
// config is not an error (found=false).
func LoadRepoConfig(repo string) (Config, bool, error) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return Config{}, false, nil
	}
	path := filepath.Join(repo, ConfigFile)
	if st, err := os.Stat(path); err == nil && !st.IsDir() {
		return LoadConfigFile(path)
	}
	if isGitRepo(repo) {
		if out, err := runGit(repo, nil, "show", "HEAD:"+ConfigFile); err == nil {
			cfg, err := parseConfig(out, repo+" HEAD:"+ConfigFile)
			if err != nil {
				return Config{}, true, err
			}
			return cfg, true, nil
		}
	}
	return Config{}, false, nil
}

// MergeConfig layers override on top of base. Omitted fields in override keep
// the base value; explicit empty include/exclude arrays clear the inherited
// list.
func MergeConfig(base, override Config) Config {
	out := base
	if override.includeSet || override.Include != nil {
		out.Include = append([]string(nil), override.Include...)
		out.includeSet = true
	}
	if override.excludeSet || override.Exclude != nil {
		out.Exclude = append([]string(nil), override.Exclude...)
		out.excludeSet = true
	}
	if override.Defaults != nil {
		v := *override.Defaults
		out.Defaults = &v
	}
	if override.gitDirSet || override.GitDir != "" {
		out.GitDir = override.GitDir
		out.gitDirSet = true
	}
	if override.gitBranchSet || override.GitBranch != "" {
		out.GitBranch = override.GitBranch
		out.gitBranchSet = true
	}
	if override.extraCommandsSet || override.ExtraCommands != nil {
		out.ExtraCommands = append([]string(nil), override.ExtraCommands...)
		out.extraCommandsSet = true
	}
	return out
}

// ResolveExclusions computes the canonical excluded subsystem list from the
// global and repository configs. Without a configured include whitelist, the
// built-in volatile DefaultExcludeGroups apply unless defaults is false.
// Exclude always wins over Include.
func ResolveExclusions(global, repo Config) ([]string, error) {
	cfg := MergeConfig(global, repo)
	include, err := normalizeExcludeGroups(cfg.Include)
	if err != nil {
		return nil, fmt.Errorf("config include: %w", err)
	}
	exclude, err := normalizeExcludeGroups(cfg.Exclude)
	if err != nil {
		return nil, fmt.Errorf("config exclude: %w", err)
	}
	allowed := map[string]bool{}
	if len(include) > 0 {
		for _, grp := range include {
			allowed[grp] = true
		}
	} else {
		for _, grp := range model.GroupOrder {
			allowed[grp] = true
		}
		defaults := true
		if cfg.Defaults != nil {
			defaults = *cfg.Defaults
		}
		if defaults {
			for _, grp := range DefaultExcludeGroups {
				delete(allowed, grp)
			}
		}
	}
	for _, grp := range exclude {
		delete(allowed, grp)
	}
	var excluded []string
	for _, grp := range model.GroupOrder {
		if !allowed[grp] {
			excluded = append(excluded, grp)
		}
	}
	return excluded, nil
}
