//go:build !windows

package credcache

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

func dialBroker(path string) (net.Conn, error) {
	if err := verifyPrivateDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		return nil, err
	}
	// Check the listener too: a key must never be handed to an impostor.
	if !peerIsCurrentUser(conn) {
		conn.Close()
		return nil, errors.New("the broker socket belongs to another user")
	}
	return conn, nil
}

// RunBroker holds the broker lock for its lifetime, so exactly one broker
// serves a home. Only the lock holder may unlink a leftover socket; if another
// broker holds it, this one exits quietly.
func RunBroker(ctx context.Context, home string) error {
	if !Supported {
		return ErrUnsupported
	}
	dir, err := runtimeDir(home)
	if err != nil {
		return err
	}
	if err = ensurePrivateDir(dir); err != nil {
		return err
	}
	release, held, err := tryLockFile(filepath.Join(dir, lockName))
	if err != nil {
		return err
	}
	if !held {
		return nil
	}
	defer release()
	hardenBrokerProcess()
	path := filepath.Join(dir, socketName)
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("%s exists and is not a socket", path)
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer listener.Close()
	return NewServer().Serve(ctx, listener)
}
