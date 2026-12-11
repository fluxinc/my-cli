//go:build windows

package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/fluxinc/my-cli/internal/credcache"
)

// Re-exec the test program as two clients and a separately detached broker.
// No 1Password account, service, network endpoint or actual secret is used.
func TestWindowsBrokerAcrossCommands(t *testing.T) {
	const marker = "MY_TEST_CACHE_PROCESS"
	args := os.Args
	if os.Getenv(marker) == "client" {
		home := os.Getenv("MY_TEST_CACHE_HOME")
		c := credcache.Client{Home: home, Spawn: func(h string) error {
			cmd := exec.Command(args[0], "-test.run=^TestWindowsBrokerAcrossCommands$")
			cmd.Env = append(os.Environ(), marker+"=broker")
			credcache.Detach(cmd)
			if e := cmd.Start(); e != nil {
				return e
			}
			return cmd.Process.Release()
		}}
		if os.Getenv("MY_TEST_CACHE_OP") == "lock" {
			if e := c.Lock(); e != nil {
				t.Fatal(e)
			}
			return
		}
		g, e := c.Get(credcache.Request{Key: credcache.Key{Service: "fixture", Account: "test"}, Resolve: func() (string, error) {
			f, e := os.OpenFile(filepath.Join(home, "calls"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				return "", e
			}
			defer f.Close()
			_, e = f.WriteString("x")
			return "synthetic", e
		}}, credcache.Settings{})
		if e != nil || !g.Cached || g.Token != "synthetic" {
			t.Fatalf("cross-process cache: %v", e)
		}
		return
	}
	if os.Getenv(marker) == "broker" {
		// Bound this test-only detached process even if a test client dies.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-time.After(50 * time.Millisecond):
					if _, err := os.Stat(filepath.Join(os.Getenv("MY_TEST_CACHE_HOME"), "stop")); err == nil {
						cancel()
						return
					}
				}
			}
		}()
		defer os.WriteFile(filepath.Join(os.Getenv("MY_TEST_CACHE_HOME"), "stopped"), nil, 0600)
		if e := credcache.RunBroker(ctx, os.Getenv("MY_TEST_CACHE_HOME")); e != nil {
			t.Fatal(e)
		}
		return
	}
	home := t.TempDir()
	defer func() {
		if err := os.WriteFile(filepath.Join(home, "stop"), nil, 0600); err != nil {
			t.Error(err)
			return
		}
		until := time.Now().Add(3 * time.Second)
		for time.Now().Before(until) {
			if _, err := os.Stat(filepath.Join(home, "stopped")); err == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Error("detached test broker failed to stop")
	}()
	for _, action := range []string{"get", "get", "lock", "get", "lock"} {
		cmd := exec.Command(args[0], "-test.run=^TestWindowsBrokerAcrossCommands$")
		cmd.Env = append(os.Environ(), marker+"=client", "MY_TEST_CACHE_HOME="+home, "MY_TEST_CACHE_OP="+action)
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%s failed: %v %s", action, e, out)
		}
	}
	data, e := os.ReadFile(filepath.Join(home, "calls"))
	if e != nil || string(data) != "xx" {
		t.Fatalf("expected two helper calls: %v", e)
	}
}
