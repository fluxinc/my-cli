package credcache

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Spawn starts the broker with an environment free of password-manager tokens.
func Spawn(executable, home string) error {
	var err error
	args := []string{"services", "auth", "broker"}
	if home != "" {
		// The broker runs from another directory, so a relative home would
		// name a different registry and socket.
		if home, err = filepath.Abs(home); err != nil {
			return err
		}
		args = append(args, "--home", home)
	}
	cmd := exec.Command(executable, args...)
	// A bare environment: the broker needs no 1Password session or tokens.
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "MYCLI_NO_UPDATE_CHECK=1", "MYCLI_DISABLE_SELF_SKILL_SYNC=1"}
	cmd.Dir = string(filepath.Separator)
	if runtime.GOOS == "windows" {
		for _, k := range []string{"SystemRoot", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP"} {
			if v := os.Getenv(k); v != "" {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		cmd.Dir = filepath.Dir(executable)
	}
	Detach(cmd)
	if err = cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
