package credcache

import (
	"context"
	"errors"
	"golang.org/x/sys/windows"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWindowsPrivatePipeCache(t *testing.T) {
	home := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	var once sync.Once
	c := Client{Home: home, Spawn: func(string) error { once.Do(func() { go func() { finished <- RunBroker(ctx, home) }() }); return nil }}
	defer func() {
		cancel()
		select {
		case err := <-finished:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("broker did not stop")
		}
	}()
	calls := 0
	req := Request{Key: Key{Service: "example", Ref: "test", Account: "test"}, Resolve: func() (string, error) { calls++; return "fixture-only", nil }}
	for i := 0; i < 2; i++ {
		g, err := c.Get(req, Settings{})
		if err != nil || !g.Cached || g.Token != "fixture-only" {
			t.Fatalf("lookup %d failed: %v", i, err)
		}
	}
	// Inspect the actual kernel object instead of trusting the SDDL string.
	path, err := c.socketPath()
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := dialBroker(path)
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetSecurityInfo(windows.Handle(pipe.(interface{ Fd() uintptr }).Fd()), windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
	pipe.Close()
	if err != nil {
		t.Fatal(err)
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	descriptor := sd.String()
	if !strings.HasPrefix(descriptor, "D:P(A;") || strings.Count(descriptor, "(") != 1 || !strings.HasSuffix(descriptor, ";;;"+me.User.Sid.String()+")") {
		t.Fatalf("unexpected pipe DACL: %s", descriptor)
	}
	if calls != 1 {
		t.Fatalf("expected one fetch, got %d", calls)
	}
	if err := c.Lock(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(req, Settings{}); err != nil || calls != 2 {
		t.Fatalf("lock did not invalidate: %v", err)
	}
	if err := RunBroker(context.Background(), home); err == nil {
		t.Fatal("duplicate pipe listener")
	}
	// A negative fetch shares the existing broker's denial cooldown.
	req.Key.Ref = "missing"
	req.Resolve = func() (string, error) { return "", errors.New("fixture declined") }
	if _, err := c.Get(req, Settings{}); err == nil {
		t.Fatal("expected denied lookup")
	}
	_, err = c.Get(req, Settings{})
	var cooldown *CooldownError
	if !errors.As(err, &cooldown) {
		t.Fatal("expected denial cooldown", err)
	}
}
