// Package credentialcache lets trusted local tool integrations reuse the
// current user's my credential broker without exposing a secret-printing CLI.
package credentialcache

import (
	"errors"
	"os"
	"os/exec"

	"github.com/fluxinc/my-cli/internal/credcache"
)

// Lookup identifies one approved operation. Account must be the resolved
// 1Password account UUID used by Fetch. Scope binds the value to its consumer
// and target; Ref distinguishes items, fields, or a selection operation.
type Lookup struct {
	Integration, Scope, Ref, Account string
	Fetch                            func() (string, error)
}

// Grant holds the resolved value and its generation for conditional invalidation.
type Grant struct {
	Value      string
	generation uint64
	key        credcache.Key
}

// Invalidate evicts the generation consumed by this operation after authentication fails.
func (g Grant) Invalidate() error {
	if g.generation == 0 {
		return nil
	}
	return (&credcache.Client{}).Invalidate(g.key, g.generation)
}

// Get uses the same per-user settings, lock, single-flight and expiry as my.
func Get(q Lookup) (Grant, error) {
	if q.Fetch == nil || q.Integration == "" || q.Scope == "" || q.Ref == "" {
		return Grant{}, errors.New("incomplete credential lookup")
	}
	if !credcache.Supported || os.Getenv("MYCLI_NO_CRED_CACHE") != "" || os.Getenv("OP_SERVICE_ACCOUNT_TOKEN") != "" || os.Getenv("OP_CONNECT_TOKEN") != "" {
		v, err := q.Fetch()
		return Grant{Value: v}, err
	}
	settings, err := credcache.LoadSettings("")
	if err != nil {
		return Grant{}, err
	}
	if settings.Disabled || q.Account == "" {
		v, err := q.Fetch()
		return Grant{Value: v}, err
	}
	c := credcache.Client{Spawn: func(home string) error {
		exe, err := exec.LookPath("my")
		if err != nil {
			return err
		}
		return credcache.Spawn(exe, home)
	}}
	key := credcache.Key{Manifest: "tool-integration/v1", Service: q.Integration, URL: q.Scope, Ref: q.Ref, Account: q.Account}
	g, err := c.Get(credcache.Request{Key: key, Resolve: q.Fetch}, settings)
	if err != nil {
		return Grant{}, err
	}
	return Grant{Value: g.Token, generation: g.Generation, key: key}, nil
}
