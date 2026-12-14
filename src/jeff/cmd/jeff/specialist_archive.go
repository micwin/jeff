// specialist_archive.go preserves specialist identities, local transcripts, and
// non-reproducible repository state for account-independent continuity. It does
// not create sessions, switch harnesses, or rebind identities.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/pelletier/go-toml/v2"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

const archivePartialExitCode = 2

type archiveRegistry struct {
	GeneratedAt  string                    `json:"generated_at"`
	ShortAliases map[string]string         `json:"short_aliases,omitempty"`
	Defaults     map[string]any            `json:"defaults,omitempty"`
	Specialists  []archiveSpecialistRecord `json:"specialists"`
}

type archiveSpecialistRecord struct {
	Alias            string         `json:"alias"`
	Description      string         `json:"description,omitempty"`
	Enabled          bool           `json:"enabled"`
	SessionKey       string         `json:"session_key,omitempty"`
	SessionID        string         `json:"session_id,omitempty"`
	Policy           map[string]any `json:"policy"`
	ConfiguredPolicy map[string]any `json:"configured_policy,omitempty"`
	PolicySource     string         `json:"policy_source,omitempty"`
	PolicyError      string         `json:"policy_error,omitempty"`
	Transcript       string         `json:"transcript,omitempty"`
	Repositories     []string       `json:"repositories,omitempty"`
	Error            string         `json:"error,omitempty"`
}

type archiveRepositoryRecord struct {
	ID       string `json:"id"`
	Root     string `json:"root"`
	Remote   string `json:"remote,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Head     string `json:"head"`
	Dirty    bool   `json:"dirty"`
	RemoteOK bool   `json:"remote_reproducible"`
	Snapshot string `json:"snapshot,omitempty"`
}

type archiveStatus struct {
	GeneratedAt        string   `json:"generated_at"`
	Specialists        int      `json:"specialists"`
	Sessions           int      `json:"sessions"`
	Repositories       int      `json:"repositories"`
	MemoryCastleDirty  bool     `json:"memory_castle_git_dirty"`
	MissingTranscripts []string `json:"missing_transcripts,omitempty"`
	Errors             []string `json:"errors,omitempty"`
}

type archiveRefreshOptions struct {
	Briefs        bool
	CodexHome     string
	SessionConfig string
}

func newSpecialistsArchiveCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "archive", Short: "Archive specialist continuity data"}
	cmd.AddCommand(
		newSpecialistsArchiveRefreshCmd(),
		newSpecialistsArchiveStatusCmd(),
		newSpecialistsArchiveSearchCmd(),
		newSpecialistsArchiveSuccessorCmd(),
	)
	return cmd
}

func newSpecialistsArchiveRefreshCmd() *cobra.Command {
	var options archiveRefreshOptions
	cmd := &cobra.Command{
		Use:   "refresh",
		Short: "Refresh specialist identities, transcripts, and repository state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := commandContextFrom(cmd)
			if err != nil {
				return err
			}
			status, err := refreshSpecialistArchive(ctx, options)
			if err != nil {
				return err
			}
			fmt.Fprintf(ctx.stdout, "Archived %d specialist(s), %d session(s), %d repository state(s).\n", status.Specialists, status.Sessions, status.Repositories)
			return nil
		},
	}
	cmd.Flags().BoolVar(&options.Briefs, "briefs", false, "Ask enabled specialists for current continuity briefs")
	cmd.Flags().StringVar(&options.CodexHome, "codex-home", "", "Override Codex home (defaults to CODEX_HOME or ~/.codex)")
	cmd.Flags().StringVar(&options.SessionConfig, "session-config", "", "Override lactl session config")
	_ = cmd.RegisterFlagCompletionFunc("codex-home", completeDirectories)
	_ = cmd.RegisterFlagCompletionFunc("session-config", completeFiles)
	return cmd
}

type archivePartialError struct{ status archiveStatus }

func (e archivePartialError) Error() string {
	return fmt.Sprintf("specialist archive refresh aborted; published archive unchanged: %s (%d missing transcript(s))", strings.Join(e.status.Errors, "; "), len(e.status.MissingTranscripts))
}

func newSpecialistsArchiveStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use: "status", Short: "Show specialist archive completeness", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := commandContextFrom(cmd)
			if err != nil {
				return err
			}
			root, err := specialistArchiveRoot(ctx)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(filepath.Join(root, "status.json"))
			if err != nil {
				return fmt.Errorf("read specialist archive status: %w", err)
			}
			fmt.Fprintln(ctx.stdout, string(data))
			return nil
		},
	}
}

func newSpecialistsArchiveSuccessorCmd() *cobra.Command {
	return &cobra.Command{
		Use: "successor", Short: "Print the successor recovery prompt", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := commandContextFrom(cmd)
			if err != nil {
				return err
			}
			root, err := specialistArchiveRoot(ctx)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(filepath.Join(root, "successor-prompt.md"))
			if err != nil {
				return fmt.Errorf("read successor prompt: %w", err)
			}
			fmt.Fprint(ctx.stdout, string(data))
			return nil
		},
	}
}

func newSpecialistsArchiveSearchCmd() *cobra.Command {
	var alias, scope string
	var regexMode bool
	var limit int
	cmd := &cobra.Command{
		Use: "search <query>", Short: "Search archived specialist transcripts offline", Args: cobra.ExactArgs(1),
		ValidArgsFunction: func(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := commandContextFrom(cmd)
			if err != nil {
				return err
			}
			return searchSpecialistArchive(ctx, args[0], alias, scope, regexMode, limit)
		},
	}
	cmd.Flags().StringVar(&alias, "alias", "", "Restrict search to one specialist alias")
	cmd.Flags().StringVar(&scope, "scope", "messages", "Search messages or all transcript events")
	cmd.Flags().BoolVar(&regexMode, "regex", false, "Interpret query as a regular expression")
	cmd.Flags().IntVar(&limit, "limit", 50, "Maximum matching events")
	_ = cmd.RegisterFlagCompletionFunc("alias", completeArchivedSpecialistAliases)
	_ = cmd.RegisterFlagCompletionFunc("scope", cobra.FixedCompletions([]string{"messages", "all"}, cobra.ShellCompDirectiveNoFileComp))
	return cmd
}

func completeDirectories(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveFilterDirs
}

func completeFiles(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveDefault
}

func completeArchivedSpecialistAliases(cmd *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	ctx, err := commandContextFrom(cmd)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	root, err := specialistArchiveRoot(ctx)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	data, err := os.ReadFile(filepath.Join(root, "registry.json"))
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var registry archiveRegistry
	if json.Unmarshal(data, &registry) != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	aliases := make([]string, 0, len(registry.Specialists))
	for _, specialist := range registry.Specialists {
		if strings.HasPrefix(specialist.Alias, toComplete) {
			aliases = append(aliases, specialist.Alias)
		}
	}
	sort.Strings(aliases)
	return aliases, cobra.ShellCompDirectiveNoFileComp
}

func refreshSpecialistArchive(ctx *commandContext, options archiveRefreshOptions) (archiveStatus, error) {
	root, err := specialistArchiveRoot(ctx)
	if err != nil {
		return archiveStatus{}, err
	}
	// Keep the published archive immutable until every capture and metadata write succeeds.
	publishedRoot := root
	root, cleanup, err := stageSpecialistArchive(publishedRoot)
	if err != nil {
		return archiveStatus{}, err
	}
	defer cleanup()
	privateRoot := filepath.Join(root, "private")
	for _, dir := range []string{root, filepath.Join(privateRoot, "sessions"), filepath.Join(privateRoot, "repositories")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return archiveStatus{}, err
		}
	}
	if err := ensureArchiveSupportFiles(root); err != nil {
		return archiveStatus{}, err
	}

	config, err := readArchiveSessionConfig(options.SessionConfig)
	if err != nil {
		return archiveStatus{}, err
	}
	aliases, err := archiveAliases(options.SessionConfig, config)
	if err != nil {
		return archiveStatus{}, err
	}
	codexHome, err := resolveCodexHome(options.CodexHome)
	if err != nil {
		return archiveStatus{}, err
	}

	registry := archiveRegistry{GeneratedAt: time.Now().Format(time.RFC3339), ShortAliases: config.ShortAliases, Defaults: config.Defaults}
	status := archiveStatus{GeneratedAt: registry.GeneratedAt}
	memoryCastleRoot := filepath.Dir(filepath.Dir(root))
	if memoryStatus, statusErr := gitOutput(memoryCastleRoot, "status", "--porcelain=v1", "--untracked-files=normal"); statusErr == nil {
		status.MemoryCastleDirty = memoryStatus != ""
	}
	repositories := map[string]archiveRepositoryRecord{}
	sessions := map[string]string{}
	for _, alias := range aliases {
		record := archiveSpecialistRecord{Alias: alias, Enabled: true, Policy: map[string]any{}}
		record.ConfiguredPolicy = config.Aliases[alias]
		policy, source, diagnostic, policyErr := archiveAliasPolicy(alias, options.SessionConfig, config)
		record.PolicySource = source
		record.PolicyError = diagnostic
		if policyErr != nil {
			record.Error = policyErr.Error()
			status.Errors = append(status.Errors, alias+": "+record.Error)
			registry.Specialists = append(registry.Specialists, record)
			continue
		}
		record.Policy = policy
		record.Description = stringPolicy(record.Policy, "description")
		record.SessionKey = stringPolicy(record.Policy, "session_key")
		if enabled, ok := record.Policy["enabled"].(bool); ok {
			record.Enabled = enabled
		}
		record.SessionID, err = resolveSessionID(record.SessionKey)
		if err != nil {
			record.Error = err.Error()
			status.Errors = append(status.Errors, alias+": "+record.Error)
		} else if record.SessionID != "" {
			if transcript, ok := sessions[record.SessionID]; ok {
				record.Transcript = transcript
			} else {
				transcript, archiveErr := archiveTranscript(codexHome, privateRoot, record.SessionID)
				if archiveErr != nil {
					status.MissingTranscripts = append(status.MissingTranscripts, alias)
					status.Errors = append(status.Errors, alias+" transcript: "+archiveErr.Error())
				} else {
					sessions[record.SessionID] = transcript
					record.Transcript = transcript
				}
			}
		}
		if cwd := stringPolicy(record.Policy, "cd"); cwd != "" {
			if pathWithin(cwd, memoryCastleRoot) {
				registry.Specialists = append(registry.Specialists, record)
				continue
			}
			repos, repoErr := archiveRepositories(cwd, privateRoot)
			if repoErr == nil {
				for _, repo := range repos {
					repositories[repo.ID] = repo
					record.Repositories = append(record.Repositories, repo.ID)
				}
			} else {
				status.Errors = append(status.Errors, alias+" repository: "+repoErr.Error())
			}
		}
		registry.Specialists = append(registry.Specialists, record)
	}

	if len(status.Errors) > 0 || len(status.MissingTranscripts) > 0 {
		return archiveStatus{}, archivePartialError{status: status}
	}
	if options.Briefs {
		briefErrors := refreshContinuityBriefs(root, registry.Specialists, options.SessionConfig)
		status.Errors = append(status.Errors, briefErrors...)
	}
	status.Specialists = len(registry.Specialists)
	status.Sessions = len(sessions)
	status.Repositories = len(repositories)
	if err := installArchiveSkillLink(publishedRoot, codexHome); err != nil {
		status.Errors = append(status.Errors, err.Error())
	}
	if len(status.Errors) > 0 {
		return archiveStatus{}, archivePartialError{status: status}
	}
	if err := writeJSON(filepath.Join(root, "registry.json"), registry); err != nil {
		return archiveStatus{}, err
	}
	repoList := make([]archiveRepositoryRecord, 0, len(repositories))
	for _, repo := range repositories {
		repoList = append(repoList, repo)
	}
	sort.Slice(repoList, func(i, j int) bool { return repoList[i].Root < repoList[j].Root })
	if err := pruneArchivePayloads(root, registry.Specialists, repoList); err != nil {
		return archiveStatus{}, err
	}
	if err := writeJSON(filepath.Join(root, "repositories.json"), repoList); err != nil {
		return archiveStatus{}, err
	}
	if err := writeJSON(filepath.Join(root, "status.json"), status); err != nil {
		return archiveStatus{}, err
	}
	if err := writeSpecialistRooms(ctx, registry.Specialists); err != nil {
		return archiveStatus{}, err
	}
	if err := publishSpecialistArchive(root, publishedRoot); err != nil {
		return archiveStatus{}, err
	}
	return status, nil
}

// Stage on the same filesystem so publication can exchange directories atomically.
// Only immutable private payloads are hardlinked; transcript replacements use rename.
func stageSpecialistArchive(root string) (string, func(), error) {
	if err := os.MkdirAll(filepath.Dir(root), 0o700); err != nil {
		return "", nil, err
	}
	lockPath := root + ".refresh.lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", nil, fmt.Errorf("lock specialist archive refresh (a stale lock requires inspection): %w", err)
	}
	_ = lock.Close()
	stage, err := os.MkdirTemp(filepath.Dir(root), ".specialist-archive-stage-")
	if err != nil {
		_ = os.Remove(lockPath)
		return "", nil, err
	}
	cleanup := func() {
		_ = os.RemoveAll(stage)
		_ = os.Remove(lockPath)
	}
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return stage, cleanup, nil
	} else if err != nil {
		cleanup()
		return "", nil, err
	}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		target := filepath.Join(stage, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("archive contains a non-regular file: %s", relative)
		}
		if strings.HasPrefix(relative, "private"+string(filepath.Separator)) && strings.HasSuffix(relative, ".gz") {
			return os.Link(path, target)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("stage specialist archive; published archive unchanged: %w", err)
	}
	return stage, cleanup, nil
}

func publishSpecialistArchive(stage, root string) error {
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(stage, root); err != nil {
			return fmt.Errorf("publish specialist archive: %w", err)
		}
		return nil
	} else if err != nil {
		return err
	}
	// Linux exchange keeps the old archive reachable until the new one is complete.
	// Fail safely on filesystems without exchange support; never remove root first.
	if err := unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, root, unix.RENAME_EXCHANGE); err != nil {
		return fmt.Errorf("publish specialist archive; published archive unchanged: %w", err)
	}
	return nil
}

func specialistArchiveRoot(ctx *commandContext) (string, error) {
	agentDir, err := ctx.store.AgentDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(agentDir, "codex", "specialist-archive"), nil
}

func pathWithin(path, root string) bool {
	path, pathErr := filepath.Abs(path)
	root, rootErr := filepath.Abs(root)
	if pathErr != nil || rootErr != nil {
		return false
	}
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func resolveCodexHome(override string) (string, error) {
	if override != "" {
		return filepath.Abs(override)
	}
	if value := os.Getenv("CODEX_HOME"); value != "" {
		return filepath.Abs(value)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".codex"), nil
}

func archiveLauncherArgs(config string, args ...string) []string {
	if config == "" {
		return args
	}
	return append([]string{"--config", config}, args...)
}

// These typed tables reject malformed recognized structures. Unknown fields are
// ignored; only the explicit policy allowlist below enters tracked metadata.
type archiveSessionConfig struct {
	Defaults     map[string]any            `toml:"defaults"`
	Aliases      map[string]map[string]any `toml:"aliases"`
	ShortAliases map[string]string         `toml:"short_aliases"`
}

func readArchiveSessionConfig(override string) (*archiveSessionConfig, error) {
	path := sessionConfigPath(override)
	data, err := os.ReadFile(path)
	if err != nil {
		// With no file, lactl can still enumerate its configured aliases. Explicit
		// overrides, unreadable files, and dangling symlinks must never fall back.
		_, statErr := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) && errors.Is(statErr, os.ErrNotExist) && override == "" && os.Getenv("CODEX_CTL_CONFIG") == "" {
			return &archiveSessionConfig{}, nil
		}
		return nil, fmt.Errorf("read lactl session config: %w", err)
	}
	var config archiveSessionConfig
	if err := toml.Unmarshal(data, &config); err != nil {
		// Parser diagnostics can quote arbitrary config text; keep values private.
		return nil, errors.New("invalid lactl session TOML; archive unchanged")
	}
	config.Defaults, err = archiveConfiguredPolicy(config.Defaults)
	if err != nil {
		return nil, fmt.Errorf("invalid lactl defaults: %w", err)
	}
	for alias, raw := range config.Aliases {
		if alias == "" || alias == "." || alias == ".." || strings.ContainsAny(alias, "/\\") {
			return nil, errors.New("invalid archive alias path in lactl config")
		}
		config.Aliases[alias], err = archiveConfiguredPolicy(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid lactl policy for %s: %w", alias, err)
		}
	}
	return &config, nil
}

func archiveAliases(override string, config *archiveSessionConfig) ([]string, error) {
	aliases := make([]string, 0, len(config.Aliases))
	if config.Aliases != nil {
		for alias := range config.Aliases {
			aliases = append(aliases, alias)
		}
	} else {
		out, err := sessionLauncherCommand(archiveLauncherArgs(override, "list")...).Output()
		if err != nil {
			return nil, fmt.Errorf("list lactl aliases: %w", err)
		}
		aliases = strings.Fields(string(out))
	}
	sort.Strings(aliases)
	return aliases, nil
}

func archiveConfiguredPolicy(raw map[string]any) (map[string]any, error) {
	result := map[string]any{}
	for key, value := range raw {
		valid := false
		switch key {
		case "description", "sandbox", "approval", "model", "provider", "cd":
			_, valid = value.(string)
		case "enabled", "search", "git_write", "delegate", "allow_extra_args", "harness_locked":
			_, valid = value.(bool)
		case "add_dirs", "allowed_callers":
			items, ok := value.([]any)
			if ok {
				stringsOnly := make([]string, 0, len(items))
				for _, item := range items {
					text, ok := item.(string)
					if !ok {
						return nil, fmt.Errorf("field %s must contain strings", key)
					}
					stringsOnly = append(stringsOnly, text)
				}
				value, valid = stringsOnly, true
			}
		case "session", "exec":
			table, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("field %s must be a table", key)
			}
			filtered := map[string]any{}
			for name, nested := range table {
				switch {
				case key == "session" && (name == "source" || name == "key"):
					if _, ok := nested.(string); !ok {
						return nil, fmt.Errorf("field session.%s must be a string", name)
					}
				case key == "exec" && name == "enabled":
					if _, ok := nested.(bool); !ok {
						return nil, errors.New("field exec.enabled must be boolean")
					}
				default:
					continue
				}
				filtered[name] = nested
			}
			value, valid = filtered, true
		default:
			continue
		}
		if !valid {
			return nil, fmt.Errorf("invalid type for field %s", key)
		}
		result[key] = value
	}
	return result, nil
}

func archiveAliasPolicy(alias, override string, config *archiveSessionConfig) (map[string]any, string, string, error) {
	out, err := sessionLauncherCommand(archiveLauncherArgs(override, "show-policy", alias)...).Output()
	if err == nil {
		policy := parsePolicy(string(out))
		if stringPolicy(policy, "session_key") == "" || stringPolicy(policy, "alias") != alias {
			return nil, "", "", errors.New("lactl returned incomplete or mismatched policy")
		}
		return policy, "lactl", "", nil
	}
	// Only a configuration-proven disabled/caller-restricted alias permits a
	// recovery snapshot. Unexpected launcher errors must abort publication.
	raw, ok := config.Aliases[alias]
	if !ok {
		return nil, "", "", fmt.Errorf("show lactl policy for %s: %w", alias, err)
	}
	configured := map[string]any{}
	for key, value := range config.Defaults {
		configured[key] = value
	}
	for key, value := range raw {
		configured[key] = value
	}
	enabled := true
	if value, ok := raw["enabled"].(bool); ok {
		enabled = value
	}
	callers, hasCallers := configured["allowed_callers"].([]string)
	if !hasCallers {
		callers = []string{"human", "primary"}
		if !boolPolicy(configured, "delegate") {
			callers = append(callers, "specialist")
		}
	}
	caller := os.Getenv("CODEX_CTL_CALLER_ROLE")
	if caller == "" {
		caller = "human"
	}
	allowed := false
	for _, role := range callers {
		allowed = allowed || role == caller
	}
	var exitErr *exec.ExitError
	if (enabled && allowed) || !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
		return nil, "", "", fmt.Errorf("show lactl policy for %s: %w", alias, err)
	}
	configured["alias"], configured["enabled"] = alias, enabled
	configured["allowed_callers"] = callers
	// Fallback is metadata only; it must not authorize brief execution.
	configured["exec_enabled"] = false
	if session, ok := raw["session"].(map[string]any); ok {
		configured["session_key"] = session["key"]
		configured["session_source"] = "vaultline"
		if source := stringPolicy(session, "source"); source != "" && source != "vaultline" {
			return nil, "", "", errors.New("unsupported configured session source")
		}
	}
	if store := os.Getenv("CODEX_CTL_VAULTLINE_STORE"); store != "" {
		_, key, ok := strings.Cut(stringPolicy(configured, "session_key"), ":")
		if !ok || key == "" {
			return nil, "", "", errors.New("configured session key must use store:key syntax")
		}
		configured["session_key"] = store + ":" + key
	}
	return configured, "configuration", fmt.Sprintf("lactl show-policy unavailable for disabled/caller-restricted alias: %v", err), nil
}

func sessionConfigPath(config string) string {
	if config != "" {
		return config
	}
	if value := os.Getenv("CODEX_CTL_CONFIG"); value != "" {
		return value
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".config")
	}
	path := filepath.Join(base, "lactl", "sessions.toml")
	// Match lactl: only an absent new path permits the legacy config fallback.
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		legacy := filepath.Join(base, "codex-ctl", "sessions.toml")
		if _, legacyErr := os.Lstat(legacy); legacyErr == nil {
			return legacy
		}
	}
	return path
}

func parsePolicy(input string) map[string]any {
	result := map[string]any{}
	var listKey string
	for _, line := range strings.Split(input, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- ") && listKey != "" {
			result[listKey] = append(result[listKey].([]string), strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
			continue
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		// lactl's human-readable policy can grow new fields. Preserve known
		// recovery fields only; unknown auth/MCP values must not enter the registry.
		switch key {
		case "alias", "requested_alias", "description", "session_source", "session_key", "sandbox", "approval", "model", "model_explicit", "provider", "provider_base_url", "provider_context_window", "search", "git_write", "delegate", "allow_extra_args", "exec_enabled", "cd", "add_dirs", "contact_handoff_dir", "allowed_callers", "enabled", "harness_locked":
		default:
			listKey = ""
			continue
		}
		if value == "" {
			listKey = key
			result[key] = []string{}
			continue
		}
		listKey = ""
		if parsed, err := strconv.ParseBool(value); err == nil {
			result[key] = parsed
		} else {
			result[key] = value
		}
	}
	return result
}

func stringPolicy(policy map[string]any, key string) string {
	value, _ := policy[key].(string)
	return value
}

func boolPolicy(policy map[string]any, key string) bool {
	value, _ := policy[key].(bool)
	return value
}

// Match lactl's standalone Vaultline routing; Jeff's optional daemon address
// must not select a different identity. Never include captured values in errors.
func resolveSessionID(key string) (string, error) {
	if key == "" {
		return "", errors.New("policy has no session key")
	}
	out, err := exec.Command("vaultline", "secret", "get", key).Output()
	if err != nil {
		return "", fmt.Errorf("read session binding %s: %w", key, err)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", fmt.Errorf("empty session id for %s", key)
	}
	return id, nil
}

func archiveTranscript(codexHome, privateRoot, sessionID string) (string, error) {
	if !regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`).MatchString(sessionID) {
		return "", errors.New("invalid Codex session id")
	}
	var candidates []string
	err := filepath.WalkDir(filepath.Join(codexHome, "sessions"), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(entry.Name(), sessionID+".jsonl") || strings.HasSuffix(entry.Name(), sessionID+".jsonl.zst") {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("transcript source is not a regular file: %s", path)
			}
			candidates = append(candidates, path)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("no local transcript for %s: %w", sessionID, os.ErrNotExist)
	}
	// Prefer plain rollouts, then lexical path, only among byte-equivalent sources.
	// Every candidate must validate; never hide corrupt or divergent history.
	sort.Slice(candidates, func(i, j int) bool {
		plainI := strings.HasSuffix(candidates[i], ".jsonl")
		plainJ := strings.HasSuffix(candidates[j], ".jsonl")
		if plainI != plainJ {
			return plainI
		}
		return candidates[i] < candidates[j]
	})
	rel := filepath.Join("private", "sessions", sessionID+".jsonl.gz")
	destination := filepath.Join(filepath.Dir(privateRoot), rel)
	byteCount, digest, err := gzipTranscript(candidates[0], destination, sessionID)
	if err != nil {
		return "", fmt.Errorf("capture transcript %s: %w", candidates[0], err)
	}
	for _, candidate := range candidates[1:] {
		n, hash, err := copyArchiveTranscript(candidate, sessionID, io.Discard)
		if err != nil {
			return "", fmt.Errorf("verify duplicate transcript %s: %w", candidate, err)
		}
		if n != byteCount || !bytes.Equal(hash, digest) {
			return "", fmt.Errorf("divergent transcript candidates for %s: %s and %s", sessionID, candidates[0], candidate)
		}
	}
	return rel, nil
}

// Include delimiters in tokens so verification and restore retain exact bytes.
// A partial last record is not a successful capture of an active Codex writer.
func splitArchiveTranscript(data []byte, atEOF bool) (int, []byte, error) {
	if index := bytes.IndexByte(data, '\n'); index >= 0 {
		return index + 1, data[:index+1], nil
	}
	if atEOF && len(data) > 0 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return 0, nil, nil
}

func gzipTranscript(source, destination, sessionID string) (int64, []byte, error) {
	out, err := os.CreateTemp(filepath.Dir(destination), ".transcript-*.tmp")
	if err != nil {
		return 0, nil, err
	}
	tmp := out.Name()
	defer os.Remove(tmp)
	defer out.Close()
	writer := gzip.NewWriter(out)
	defer writer.Close()
	byteCount, digest, err := copyArchiveTranscript(source, sessionID, writer)
	if err != nil {
		return 0, nil, err
	}
	if err := writer.Close(); err != nil {
		return 0, nil, err
	}
	if err := out.Sync(); err != nil {
		return 0, nil, err
	}
	if err := out.Close(); err != nil {
		return 0, nil, err
	}
	if err := verifyArchiveTranscript(tmp, byteCount, digest); err != nil {
		return 0, nil, err
	}
	if err := os.Rename(tmp, destination); err != nil {
		return 0, nil, err
	}
	return byteCount, digest, nil
}

// Decode and validate one stream with bounded line and decoder memory. The digest
// covers every decoded byte, including record delimiters, without loading history.
func copyArchiveTranscript(source, sessionID string, destination io.Writer) (int64, []byte, error) {
	in, err := os.Open(source)
	if err != nil {
		return 0, nil, err
	}
	defer in.Close()
	before, err := in.Stat()
	if err != nil {
		return 0, nil, err
	}
	if !before.Mode().IsRegular() {
		return 0, nil, errors.New("transcript source is not a regular file")
	}
	var reader io.Reader = in
	if strings.HasSuffix(source, ".zst") {
		decoder, err := zstd.NewReader(in, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxMemory(64<<20))
		if err != nil {
			return 0, nil, err
		}
		defer decoder.Close()
		reader = decoder
	}
	hash := sha256.New()
	sink := io.MultiWriter(destination, hash)
	var byteCount int64
	var records int
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	scanner.Split(splitArchiveTranscript)
	for scanner.Scan() {
		line := scanner.Bytes()
		var event struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(line, &event); err != nil {
			return 0, nil, fmt.Errorf("invalid JSONL record %d: %w", records+1, err)
		}
		if records == 0 && event.Type != "session_meta" {
			return 0, nil, errors.New("transcript does not start with session metadata")
		}
		if event.Type == "session_meta" {
			var metadata struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(event.Payload, &metadata); err != nil {
				return 0, nil, fmt.Errorf("invalid session metadata: %w", err)
			}
			if metadata.ID != sessionID {
				return 0, nil, errors.New("transcript session metadata does not match requested identity")
			}
		}
		if event.Type == "" {
			return 0, nil, fmt.Errorf("JSONL record %d has no event type", records+1)
		}
		n, err := sink.Write(line)
		if err != nil {
			return 0, nil, err
		}
		byteCount += int64(n)
		records++
	}
	if err := scanner.Err(); err != nil {
		return 0, nil, fmt.Errorf("read complete transcript: %w", err)
	}
	if records == 0 {
		return 0, nil, errors.New("empty transcript")
	}
	// Reject a changing or replaced source rather than publish an unverified prefix.
	after, err := os.Stat(source)
	if err != nil {
		return 0, nil, err
	}
	if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return 0, nil, errors.New("transcript changed during capture; retry refresh")
	}
	return byteCount, hash.Sum(nil), nil
}

func verifyArchiveTranscript(path string, byteCount int64, digest []byte) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer reader.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, reader)
	if err != nil {
		return fmt.Errorf("verify archived transcript: %w", err)
	}
	if n != byteCount || !bytes.Equal(hash.Sum(nil), digest) {
		return errors.New("archived transcript byte count or SHA-256 mismatch")
	}
	return nil
}

func archiveRepositories(cwd, privateRoot string) ([]archiveRepositoryRecord, error) {
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, nil
	}
	roots := []string{root}
	output, _ := gitOutput(root, "submodule", "foreach", "--recursive", "--quiet", "pwd")
	for _, candidate := range strings.Split(output, "\n") {
		candidate = strings.TrimSpace(candidate)
		if candidate != "" {
			roots = append(roots, candidate)
		}
	}
	seen := map[string]bool{}
	var records []archiveRepositoryRecord
	for _, candidate := range roots {
		canonical, resolveErr := filepath.EvalSymlinks(candidate)
		if resolveErr != nil {
			return nil, resolveErr
		}
		if seen[canonical] {
			continue
		}
		seen[canonical] = true
		record, archiveErr := archiveRepositoryRoot(canonical, privateRoot)
		if archiveErr != nil {
			return nil, archiveErr
		}
		records = append(records, record)
	}
	return records, nil
}

func archiveRepositoryRoot(root, privateRoot string) (archiveRepositoryRecord, error) {
	head, err := gitOutput(root, "rev-parse", "HEAD")
	if err != nil {
		return archiveRepositoryRecord{}, err
	}
	branch, _ := gitOutput(root, "branch", "--show-current")
	remote, _ := gitOutput(root, "remote", "get-url", "origin")
	remote = sanitizeRemoteURL(remote)
	status, err := gitOutput(root, "status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return archiveRepositoryRecord{}, err
	}
	dirty := status != ""
	remoteOK := false
	if remote != "" && !dirty {
		refs, refsErr := gitOutput(root, "ls-remote", "origin")
		remoteOK = refsErr == nil && strings.Contains(refs, head)
	}
	idHash := sha256.Sum256([]byte(root))
	record := archiveRepositoryRecord{ID: hex.EncodeToString(idHash[:12]), Root: root, Remote: remote, Branch: branch, Head: head, Dirty: dirty, RemoteOK: remoteOK}
	if remoteOK {
		return record, nil
	}
	snapshot, err := snapshotRepository(root, privateRoot)
	if err != nil {
		return archiveRepositoryRecord{}, err
	}
	record.Snapshot = snapshot
	return record, nil
}

func gitOutput(root string, args ...string) (string, error) {
	all := append([]string{"-C", root}, args...)
	out, err := exec.Command("git", all...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func sanitizeRemoteURL(remote string) string {
	if strings.Contains(remote, "://") {
		prefix, rest, _ := strings.Cut(remote, "://")
		if at := strings.LastIndex(rest, "@"); at >= 0 {
			return prefix + "://" + rest[at+1:]
		}
	}
	return remote
}

func snapshotRepository(root, privateRoot string) (string, error) {
	filesRaw, err := exec.Command("git", "-C", root, "ls-files", "-co", "--exclude-standard", "-z").Output()
	if err != nil {
		return "", err
	}
	files := strings.Split(strings.TrimSuffix(string(filesRaw), "\x00"), "\x00")
	sort.Strings(files)
	hash := sha256.New()
	existingFiles := make([]string, 0, len(files))
	for _, name := range files {
		if name == "" {
			continue
		}
		info, statErr := os.Lstat(filepath.Join(root, name))
		if errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if statErr != nil {
			return "", statErr
		}
		existingFiles = append(existingFiles, name)
		fmt.Fprintf(hash, "%s\x00%d\x00", name, info.Mode())
		if info.Mode().IsRegular() {
			file, openErr := os.Open(filepath.Join(root, name))
			if openErr != nil {
				return "", openErr
			}
			_, copyErr := io.Copy(hash, file)
			_ = file.Close()
			if copyErr != nil {
				return "", copyErr
			}
		} else if info.Mode()&os.ModeSymlink != 0 {
			target, linkErr := os.Readlink(filepath.Join(root, name))
			if linkErr != nil {
				return "", linkErr
			}
			_, _ = io.WriteString(hash, target)
		}
	}
	contentID := hex.EncodeToString(hash.Sum(nil))
	rel := filepath.Join("private", "repositories", contentID+".tar.gz")
	destination := filepath.Join(filepath.Dir(privateRoot), rel)
	if _, statErr := os.Stat(destination); statErr == nil {
		return rel, nil
	}
	cmd := exec.Command("tar", "-czf", destination, "--null", "-T", "-")
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(strings.Join(existingFiles, "\x00") + "\x00")
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		return "", fmt.Errorf("snapshot repository: %w: %s", runErr, strings.TrimSpace(string(out)))
	}
	return rel, nil
}

func ensureArchiveSupportFiles(root string) error {
	files := map[string]string{
		"SKILL.md": `---
name: specialist-archive
description: Preserve, inspect, search, and rebuild Jeff specialist identities, roles, transcripts, policies, and non-reproducible repository state. Use when specialist continuity may be lost, a Codex account changes, an archive refresh is requested, or a successor agent must recover prior specialist knowledge.
---

# Specialist Archive

Run ` + "`jeff specialists archive refresh`" + ` to update deterministic archive data. Add ` + "`--briefs`" + ` when current role and open-work summaries should be requested from enabled specialists.

Use ` + "`jeff specialists archive status`" + ` before relying on completeness and ` + "`jeff specialists archive search`" + ` for targeted offline transcript search. Never copy transcript content into tracked files without reviewing it for secrets and private data.

Use ` + "`jeff specialists archive successor`" + ` when rebuilding Jeff under another account. Preserve historical session ids as identity records; never overwrite persistent bindings without explicit human approval.
`,
		"agents/openai.yaml": `interface:
  display_name: "Specialist Archive"
  short_description: "Archive and recover Jeff specialists"
  default_prompt: "Refresh or inspect the Jeff specialist continuity archive."
`,
		"successor-prompt.md": `# Jeff Successor Recovery Prompt

You are rebuilding Jeff's specialist team from its persistent Memory Castle.

1. Run ` + "`~/.local/share/jeff/memcastle/codex/prepare-context.sh --quiet`" + `.
2. Read ` + "`codex/index.md`" + `, this archive's ` + "`registry.json`" + `, ` + "`repositories.json`" + `, and each ` + "`codex/specialists/<alias>/`" + ` room.
3. Treat every archived session id as historical identity and continuity. Attempt resume first, but do not assume another account can resume it.
4. If replacement sessions are required, present the old and proposed new ids and obtain explicit human approval before changing any Vaultline binding.
5. Clone remote-reproducible repositories at the recorded commit. Restore only repositories with a ` + "`snapshot`" + ` field from the Git-excluded private archive.
6. Search archived transcripts with ` + "`jeff specialists archive search`" + ` only when role files and current-state briefs are insufficient.
7. Validate the rebuilt registry with ` + "`lactl list`" + ` and bounded smoke calls before declaring recovery complete.
`,
		"private/.gitignore": "*\n!.gitignore\n",
	}
	for relative, content := range files {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

func pruneArchivePayloads(root string, specialists []archiveSpecialistRecord, repositories []archiveRepositoryRecord) error {
	keepSessions := map[string]bool{}
	for _, specialist := range specialists {
		if specialist.Transcript != "" {
			keepSessions[filepath.Clean(filepath.Join(root, specialist.Transcript))] = true
		}
	}
	keepRepositories := map[string]bool{}
	for _, repository := range repositories {
		if repository.Snapshot != "" {
			keepRepositories[filepath.Clean(filepath.Join(root, repository.Snapshot))] = true
		}
	}
	for _, target := range []struct {
		dir       string
		extension string
		keep      map[string]bool
	}{
		{filepath.Join(root, "private", "sessions"), ".jsonl.gz", keepSessions},
		{filepath.Join(root, "private", "repositories"), ".tar.gz", keepRepositories},
	} {
		entries, err := os.ReadDir(target.dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			path := filepath.Join(target.dir, entry.Name())
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), target.extension) || target.keep[path] {
				continue
			}
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("remove stale archive payload %s: %w", path, err)
			}
		}
	}
	return nil
}

func writeSpecialistRooms(ctx *commandContext, specialists []archiveSpecialistRecord) error {
	agentDir, err := ctx.store.AgentDir()
	if err != nil {
		return err
	}
	root := filepath.Join(agentDir, "codex", "specialists")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	var index strings.Builder
	index.WriteString("# Specialist Rooms\n\nGenerated pointers to archived specialist identities and roles.\n\n")
	for _, specialist := range specialists {
		dir := filepath.Join(root, specialist.Alias)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		fmt.Fprintf(&index, "- [%s](%s/index.md): %s\n", specialist.Alias, specialist.Alias, specialist.Description)
		content := fmt.Sprintf("# %s Specialist\n\n- Enabled: %t\n- Session id: `%s`\n- Session key: `%s`\n- Role: %s\n- Archive record: `../../specialist-archive/registry.json`\n", specialist.Alias, specialist.Enabled, specialist.SessionID, specialist.SessionKey, specialist.Description)
		if err := os.WriteFile(filepath.Join(dir, "index.md"), []byte(content), 0o600); err != nil {
			return err
		}
		if err := writeJSON(filepath.Join(dir, "runtime.json"), specialist); err != nil {
			return err
		}
		rolePath := filepath.Join(dir, "role.md")
		if _, err := os.Stat(rolePath); errors.Is(err, os.ErrNotExist) {
			role := fmt.Sprintf("# Role\n\n%s\n", specialist.Description)
			if writeErr := os.WriteFile(rolePath, []byte(role), 0o600); writeErr != nil {
				return writeErr
			}
		}
	}
	return os.WriteFile(filepath.Join(root, "index.md"), []byte(index.String()), 0o600)
}

func installArchiveSkillLink(root, codexHome string) error {
	skillsDir := filepath.Join(codexHome, "skills")
	if err := os.MkdirAll(skillsDir, 0o700); err != nil {
		return err
	}
	link := filepath.Join(skillsDir, "specialist-archive")
	if target, err := os.Readlink(link); err == nil {
		if target == root {
			return nil
		}
		return fmt.Errorf("specialist archive skill link points to %s", target)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("specialist archive skill path exists and is not a symlink")
	}
	return os.Symlink(root, link)
}

func refreshContinuityBriefs(root string, specialists []archiveSpecialistRecord, config string) []string {
	type job struct {
		alias     string
		sessionID string
		aliases   []string
	}
	jobs := make(chan job)
	errorsChannel := make(chan string, len(specialists))
	seen := map[string]bool{}
	var workers sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for item := range jobs {
				prompt := "Goal: create a concise continuity brief for a future replacement agent.\nNeed: exact role, durable knowledge locations, current work, open risks, and restart instructions.\nRules: English; no secrets or secret values; do not change files; high semantic density."
				command := sessionLauncherCommand(archiveLauncherArgs(config, "exec", item.alias, "--", prompt)...)
				var stdout strings.Builder
				var stderr strings.Builder
				command.Stdout = &stdout
				command.Stderr = &stderr
				if err := command.Run(); err != nil {
					message := strings.TrimSpace(stderr.String())
					if message == "" {
						message = strings.TrimSpace(stdout.String())
					}
					errorsChannel <- item.alias + " brief: " + message
					continue
				}
				brief := cleanSessionOutput(stdout.String())
				for _, alias := range item.aliases {
					path := filepath.Join(filepath.Dir(root), "specialists", alias, "current-state.md")
					if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
						errorsChannel <- alias + " brief: " + err.Error()
						continue
					}
					content := fmt.Sprintf("# Current State\n\nUpdated: %s\nShared session: `%s`\nCollected through alias: `%s`\n\n%s\n", time.Now().Format(time.RFC3339), item.sessionID, item.alias, brief)
					if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
						errorsChannel <- alias + " brief: " + err.Error()
					}
				}
			}
		}()
	}
	groups := map[string][]archiveSpecialistRecord{}
	for _, specialist := range specialists {
		if !specialist.Enabled || specialist.PolicySource == "configuration" || specialist.SessionID == "" {
			continue
		}
		groups[specialist.SessionID] = append(groups[specialist.SessionID], specialist)
	}
	for sessionID, group := range groups {
		if seen[sessionID] {
			continue
		}
		seen[sessionID] = true
		representative := group[0].Alias
		aliases := make([]string, 0, len(group))
		for _, specialist := range group {
			aliases = append(aliases, specialist.Alias)
			if boolPolicy(specialist.Policy, "exec_enabled") {
				representative = specialist.Alias
			}
		}
		sort.Strings(aliases)
		jobs <- job{alias: representative, sessionID: sessionID, aliases: aliases}
	}
	close(jobs)
	workers.Wait()
	close(errorsChannel)
	var result []string
	for value := range errorsChannel {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func searchSpecialistArchive(ctx *commandContext, query, alias, scope string, regexMode bool, limit int) error {
	if scope != "messages" && scope != "all" {
		return errors.New("scope must be messages or all")
	}
	if limit < 1 {
		return errors.New("limit must be positive")
	}
	root, err := specialistArchiveRoot(ctx)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(root, "registry.json"))
	if err != nil {
		return err
	}
	var registry archiveRegistry
	if err := json.Unmarshal(data, &registry); err != nil {
		return err
	}
	pattern := regexp.QuoteMeta(query)
	if regexMode {
		pattern = query
	}
	matcher, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return fmt.Errorf("invalid regex: %w", err)
	}
	count := 0
	seenSessions := map[string]bool{}
	for _, specialist := range registry.Specialists {
		if alias != "" && specialist.Alias != alias {
			continue
		}
		if specialist.Transcript == "" || seenSessions[specialist.SessionID] {
			continue
		}
		seenSessions[specialist.SessionID] = true
		path := filepath.Join(root, filepath.FromSlash(specialist.Transcript))
		matches, searchErr := searchTranscript(path, matcher, scope, limit-count)
		if searchErr != nil {
			return searchErr
		}
		for _, match := range matches {
			fmt.Fprintf(ctx.stdout, "%s\t%s\n", specialist.Alias, match)
			count++
			if count >= limit {
				return nil
			}
		}
	}
	return nil
}

func searchTranscript(path string, matcher *regexp.Regexp, scope string, limit int) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	var matches []string
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if scope == "messages" && !isMessageEvent(line) {
			continue
		}
		if matcher.MatchString(line) {
			matches = append(matches, shortenArchiveMatch(line))
			if len(matches) >= limit {
				break
			}
		}
	}
	return matches, scanner.Err()
}

func isMessageEvent(line string) bool {
	return strings.Contains(line, `"type":"message"`) || strings.Contains(line, `"type":"user_message"`) || strings.Contains(line, `"type":"agent_message"`)
}

func shortenArchiveMatch(line string) string {
	line = strings.ReplaceAll(line, "\t", " ")
	if len(line) > 500 {
		return line[:500] + "..."
	}
	return line
}
