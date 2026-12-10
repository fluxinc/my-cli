package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fluxinc/my-cli/internal/manifest"
	"github.com/fluxinc/my-cli/internal/umbrella"
)

type workspaceCheckFixture struct {
	home, root, manifest, manifestWriter, remote, content, contentWriter string
}

func newWorkspaceCheckFixture(t *testing.T, interval string) workspaceCheckFixture {
	t.Helper()
	t.Setenv(workspaceCheckEnv, "")
	t.Setenv("MYCLI_NO_UPDATE_CHECK", "1")
	t.Setenv(contractManifestEnv, "")
	home := t.TempDir()
	root := filepath.Join(home, "acme")
	result, err := (app{}).createInitScaffold(initOptions{orgID: "acme", home: home, umbrellaPath: root})
	if err != nil {
		t.Fatal(err)
	}
	if interval != "" {
		doc, _, err := manifest.LoadDocument(result.RepoPath)
		if err != nil {
			t.Fatal(err)
		}
		doc.Sync.WorkspaceCheckInterval = interval
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		writeCLITestFile(t, filepath.Join(result.RepoPath, "manifest.json"), string(data))
		commitCLIGit(t, result.RepoPath, "Set workspace check interval")
	}
	if err := umbrella.SaveWorkspace(root, umbrella.Workspace{Organization: "acme", ManifestRef: "acme"}); err != nil {
		t.Fatal(err)
	}
	return workspaceCheckFixture{
		home: home, root: root, manifest: result.RepoPath,
		manifestWriter: workspaceCheckRemote(t, home, result.RepoPath, "manifest"),
		content:        result.ContentPath, contentWriter: workspaceCheckRemote(t, home, result.ContentPath, "content"),
		remote: filepath.Join(home, "manifest.git"),
	}
}

func workspaceCheckRemote(t *testing.T, home, checkout, name string) string {
	t.Helper()
	remote := filepath.Join(home, name+".git")
	writer := filepath.Join(home, name+"-writer")
	runCLIGit(t, home, "init", "-q", "--bare", "--initial-branch=master", remote)
	runCLIGit(t, checkout, "remote", "add", "origin", remote)
	runCLIGit(t, checkout, "push", "-q", "-u", "origin", "master")
	runCLIGit(t, home, "clone", "-q", remote, writer)
	return writer
}

func (f workspaceCheckFixture) cache() string {
	return filepath.Join(f.root, umbrella.DirName, workspaceCheckFile)
}

func (f workspaceCheckFixture) run(t *testing.T, enabled bool, args ...string) (string, string) {
	t.Helper()
	var out, log bytes.Buffer
	a := app{stdout: &out, stderr: &log}
	if enabled {
		a.behindCheck = checkWorkspaceBehind
	}
	args = append(append([]string{"my"}, args...), "--home="+f.home)
	if err := a.run(args); err != nil {
		t.Fatalf("run %q: %v\nstdout: %s\nstderr: %s", args, err, &out, &log)
	}
	return out.String(), log.String()
}

func advanceWorkspaceRemote(t *testing.T, writer, text string) {
	t.Helper()
	writeCLITestFile(t, filepath.Join(writer, "freshness-test.md"), text)
	commitAndPushCLIGit(t, writer, text)
}

func TestWorkspaceCheckWarnsWithoutChangingStdoutOrCheckout(t *testing.T) {
	f := newWorkspaceCheckFixture(t, "")
	head := gitCLIOutput(t, f.manifest, "rev-parse", "HEAD")
	advanceWorkspaceRemote(t, f.manifestWriter, "manifest update")
	advanceWorkspaceRemote(t, f.contentWriter, "first content update")
	advanceWorkspaceRemote(t, f.contentWriter, "second content update")
	writeCLITestFile(t, filepath.Join(f.content, "untracked.md"), "local work")
	baseline, _ := f.run(t, false, "manifests", "list")
	out, log := f.run(t, true, "manifests", "list")
	want := "warning: workspace is 3 commits behind origin (content:workspace 2, manifest:acme 1); run `my sync`\n"
	if out != baseline || log != want {
		t.Fatalf("stdout = %q (want %q), stderr = %q (want %q)", out, baseline, log, want)
	}
	if got := gitCLIOutput(t, f.manifest, "rev-parse", "HEAD"); got != head {
		t.Fatalf("warning changed manifest HEAD from %s to %s", head, got)
	}
	advanceWorkspaceRemote(t, f.manifestWriter, "not due yet")
	_, log = f.run(t, true, "manifests", "list")
	if log != want {
		t.Fatalf("cached refs: stderr = %q, want %q", log, want)
	}
}

func TestWorkspaceCheckSkipsFetch(t *testing.T) {
	f := newWorkspaceCheckFixture(t, "off")
	advanceWorkspaceRemote(t, f.manifestWriter, "remote only")
	cases := []struct {
		name, interval string
		args           []string
	}{
		{"manifest off", "", []string{"manifests", "list"}},
		{"env zero", "0", []string{"manifests", "list"}},
		{"env off", "off", []string{"manifests", "list"}},
		{"invalid env falls back to manifest off", "soon", []string{"manifests", "list"}},
		{"json", "2h", []string{"manifests", "list", "--json"}},
		{"json equals", "2h", []string{"manifests", "list", "--json=true"}},
		{"sync", "2h", []string{"sync", "--print", "--umbrella", f.root}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(workspaceCheckEnv, tc.interval)
			_, log := f.run(t, true, tc.args...)
			if strings.Contains(log, "warning: workspace is") {
				t.Fatalf("unexpected warning: %s", log)
			}
			if _, err := os.Stat(f.cache()); !os.IsNotExist(err) {
				t.Fatalf("check should not write fetch state: %v", err)
			}
			if count := gitCLIOutput(t, f.manifest, "rev-list", "--count", "HEAD..origin/master"); strings.TrimSpace(count) != "0" {
				t.Fatalf("unexpected fetch, behind %s", count)
			}
		})
	}
	t.Setenv(workspaceCheckEnv, "2h")
	_, log := f.run(t, true, "manifests", "list")
	if !strings.Contains(log, "1 commit behind origin") {
		t.Fatalf("env override should enable manifest-disabled check: %s", log)
	}
}

func TestWorkspaceCheckThrottlesFailedFetchAndSuppressesStaleRefs(t *testing.T) {
	f := newWorkspaceCheckFixture(t, "")
	advanceWorkspaceRemote(t, f.manifestWriter, "cached remote change")
	runCLIGit(t, f.manifest, "fetch", "origin")
	runCLIGit(t, f.manifest, "remote", "set-url", "origin", filepath.Join(f.home, "missing.git"))
	_, log := f.run(t, true, "manifests", "list")
	if log != "" {
		t.Fatalf("failed fetch should be silent: %s", log)
	}
	state, err := loadWorkspaceCheckState(f.cache())
	if err != nil {
		t.Fatal(err)
	}
	key := "manifest:acme:acme"
	record := state.Repos[key]
	if record.LastAttempt.IsZero() || !record.FetchFailed {
		t.Fatalf("failed attempt not cached: %+v", record)
	}
	runCLIGit(t, f.manifest, "remote", "set-url", "origin", f.remote)
	_, log = f.run(t, true, "manifests", "list")
	if log != "" {
		t.Fatalf("cached failure should suppress stale refs: %s", log)
	}
	record.LastAttempt = time.Now().Add(-3 * time.Hour)
	state.Repos[key] = record
	if err := saveWorkspaceCheckState(f.cache(), state); err != nil {
		t.Fatal(err)
	}
	_, log = f.run(t, true, "manifests", "list")
	if !strings.Contains(log, "1 commit behind origin") {
		t.Fatalf("check should retry after the interval: %s", log)
	}
}

func TestWorkspaceCheckLocalOnlyAndExplicitUmbrella(t *testing.T) {
	f := newWorkspaceCheckFixture(t, "")
	advanceWorkspaceRemote(t, f.manifestWriter, "already fetched")
	runCLIGit(t, f.manifest, "fetch", "origin")
	advanceWorkspaceRemote(t, f.manifestWriter, "not yet fetched")
	explicit := t.TempDir()
	if err := umbrella.SaveWorkspace(explicit, umbrella.Workspace{Organization: "acme", ManifestRef: "acme"}); err != nil {
		t.Fatal(err)
	}
	_, log := f.run(t, true, "root", "--no-refresh", "--manifest=acme", "--umbrella", explicit)
	if !strings.Contains(log, "1 commit behind origin") {
		t.Fatalf("local-only check should warn using existing refs: %s", log)
	}
	f.run(t, true, "doctor", "--no-fetch", "--manifest", "acme", "--umbrella="+explicit)
	if _, err := os.Stat(filepath.Join(explicit, umbrella.DirName, workspaceCheckFile)); !os.IsNotExist(err) {
		t.Fatalf("local-only checks should not write fetch state: %v", err)
	}
	if count := gitCLIOutput(t, f.manifest, "rev-list", "--count", "HEAD..origin/master"); strings.TrimSpace(count) != "1" {
		t.Fatalf("local-only checks fetched: behind %s", count)
	}
}

func TestWorkspaceCheckUsesExplicitManifestOutsideItsUmbrella(t *testing.T) {
	f := newWorkspaceCheckFixture(t, "")
	unrelated := t.TempDir()
	if err := umbrella.SaveWorkspace(unrelated, umbrella.Workspace{Organization: "other", ManifestRef: "other"}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(unrelated)
	advanceWorkspaceRemote(t, f.manifestWriter, "remote update")
	_, log := f.run(t, true, "workspaces", "list", "--manifest", "acme")
	if !strings.Contains(log, "1 commit behind origin") {
		t.Fatalf("check should use the explicitly selected manifest's umbrella: %s", log)
	}
}

func TestWorkspaceCheckDoesNotWarnForDivergedCheckout(t *testing.T) {
	f := newWorkspaceCheckFixture(t, "")
	advanceWorkspaceRemote(t, f.manifestWriter, "remote change")
	writeCLITestFile(t, filepath.Join(f.manifest, "local.md"), "local commit")
	commitCLIGit(t, f.manifest, "local change")
	_, log := f.run(t, true, "manifests", "list")
	if log != "" {
		t.Fatalf("diverged checkout should be left to doctor: %s", log)
	}
}

func TestWorkspaceCheckFlagBoundary(t *testing.T) {
	opts := workspaceCheckArgs([]string{"my", "ai", "--home=/tmp/home", "claude", "--", "--json", "--home=/tmp/other", "--no-refresh"})
	if opts.skip || opts.localOnly || opts.home != "/tmp/home" {
		t.Fatalf("harness arguments changed the check options: %+v", opts)
	}
	for _, args := range [][]string{
		{"my", "help"}, {"my", "--version"}, {"my", "update", "--check"},
		{"my", "contract", "pending"}, {"my", "mounts", "--help"},
	} {
		if !workspaceCheckArgs(args).skip {
			t.Errorf("should skip %q", args)
		}
	}
}

func TestWorkspaceCheckIntervalPrecedence(t *testing.T) {
	for _, tc := range []struct {
		env, manifest string
		want          time.Duration
	}{
		{"30m", "90m", 30 * time.Minute},
		{"off", "90m", 0},
		{"", "90m", 90 * time.Minute},
		{"soon", "90m", 90 * time.Minute},
		{"-5m", "90m", 90 * time.Minute},
		{"", "0s", 0},
		{"soon", "", 2 * time.Hour},
		{"", "", 2 * time.Hour},
	} {
		if got := workspaceCheckInterval(tc.env, tc.manifest); got != tc.want {
			t.Errorf("workspaceCheckInterval(%q, %q) = %s, want %s", tc.env, tc.manifest, got, tc.want)
		}
	}
}
