package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fluxinc/my-cli/internal/manifest"
	"github.com/fluxinc/my-cli/internal/syncer"
	"github.com/fluxinc/my-cli/internal/umbrella"
)

const (
	workspaceCheckFile            = "workspace-check.json"
	workspaceCheckEnv             = "MYCLI_WORKSPACE_CHECK_INTERVAL"
	defaultWorkspaceCheckInterval = 2 * time.Hour
)

type workspaceCheckState struct {
	Repos map[string]workspaceCheckRecord `json:"repos"`
}

type workspaceCheckRecord struct {
	LastAttempt time.Time `json:"last_attempt"`
	FetchFailed bool      `json:"fetch_failed,omitempty"`
}

func workspaceCheckInterval(env, configured string) time.Duration {
	for _, value := range []string{env, configured} {
		if interval, ok := manifest.ParseWorkspaceCheckInterval(value); ok {
			return interval
		}
	}
	return defaultWorkspaceCheckInterval
}

type workspaceCheckOptions struct {
	home, umbrella, manifest string
	skip, localOnly          bool
}

func workspaceCheckArgs(args []string) workspaceCheckOptions {
	opts := workspaceCheckOptions{}
	if len(args) < 2 || contractHookInvocation(args) || (len(args) > 2 && args[2] == "help") {
		opts.skip = true
		return opts
	}
	switch args[1] {
	case "help", "-h", "--help", "version", "-v", "--version", "update", "sync":
		opts.skip = true
		return opts
	}

	// Inspect only CLI arguments. Flag sets and command execution remain
	// responsible for validating the arguments and their values.
	var noFetch, noRefresh bool
	for i := 2; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		name, value, assigned := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		switch name {
		case "h", "help", "json":
			opts.skip = true
			return opts
		case "home", "umbrella", "manifest":
			if !assigned && i+1 < len(args) && args[i+1] != "--" {
				i++
				value = args[i]
			}
			switch name {
			case "home":
				opts.home = value
			case "umbrella":
				opts.umbrella = value
			case "manifest":
				opts.manifest = value
			}
		case "no-fetch", "no-refresh":
			enabled := true
			if assigned {
				enabled, _ = strconv.ParseBool(value)
			}
			if name == "no-fetch" {
				noFetch = enabled
			} else {
				noRefresh = enabled
			}
		}
	}
	opts.localOnly = noFetch || noRefresh
	return opts
}

func checkWorkspaceBehind(a app, args []string) {
	opts := workspaceCheckArgs(args)
	if opts.skip {
		return
	}
	env := os.Getenv(workspaceCheckEnv)
	if interval, ok := manifest.ParseWorkspaceCheckInterval(env); ok && interval == 0 {
		return
	}

	home, err := resolveHome(opts.home)
	if err != nil {
		return
	}
	root, err := resolveMyRoot(home, opts.manifest, opts.umbrella)
	if err != nil || !hasMyDir(root) {
		return
	}
	doc, err := launchGuidanceDoc(home, opts.manifest, root)
	if err != nil {
		return
	}
	interval := workspaceCheckInterval(env, doc.doc.Sync.WorkspaceCheckInterval)
	if interval == 0 {
		return
	}
	entries, err := a.collectSyncEntries(home, doc.ref.Name, root, "local")
	if err != nil {
		return
	}

	statePath := filepath.Join(root, umbrella.DirName, workspaceCheckFile)
	state, err := loadWorkspaceCheckState(statePath)
	if err != nil {
		return
	}
	now := time.Now()
	var total int
	var counts []string
	changed := false
	for _, entry := range entries {
		if !autoRefreshEntryAllowed(entry) {
			continue
		}
		key := autoRefreshKey(entry)
		record := state.Repos[key]
		fetch := !opts.localOnly && !record.LastAttempt.Add(interval).After(now)
		if !fetch && record.FetchFailed {
			continue
		}
		result := syncer.Inspect([]syncer.Entry{entry}, syncer.InspectOptions{Fetch: fetch})[0]
		if fetch {
			state.Repos[key] = workspaceCheckRecord{LastAttempt: now, FetchFailed: result.FetchError != ""}
			changed = true
		}
		// Leave diverged checkouts to doctor. Dirty checkouts can still
		// benefit from my sync's stash or commit guidance.
		if result.Status == "failed" || result.BehindUnknown || result.Behind <= 0 ||
			result.Ahead != 0 {
			continue
		}
		total += result.Behind
		counts = append(counts, fmt.Sprintf("%s:%s %d", result.Role, result.ID, result.Behind))
	}
	if changed {
		// The check is best-effort and cannot fail the command.
		_ = saveWorkspaceCheckState(statePath, state)
	}
	if total > 0 {
		slices.Sort(counts)
		unit := "commits"
		if total == 1 {
			unit = "commit"
		}
		fmt.Fprintf(a.stderr, "warning: workspace is %d %s behind origin (%s); run `my sync`\n",
			total, unit, strings.Join(counts, ", "))
	}
}

func loadWorkspaceCheckState(path string) (workspaceCheckState, error) {
	var state workspaceCheckState
	data, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(data, &state); err != nil {
			return state, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return state, err
	}
	if state.Repos == nil {
		state.Repos = make(map[string]workspaceCheckRecord)
	}
	return state, nil
}

func saveWorkspaceCheckState(path string, state workspaceCheckState) error {
	// Replace atomically so another invocation never reads a partial cache.
	file, err := os.CreateTemp(filepath.Dir(path), "workspace-check-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(state)
	if err := file.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	return os.Rename(file.Name(), path)
}
