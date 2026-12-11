package credcache

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const Supported = true

// No socket or lock file is created on Windows. The kernel owns the pipe
// namespace and go-winio claims the first instance with FILE_CREATE.
func ensurePrivateDir(string) error { return nil }

func pipeIdentity(path string) (string, *windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", nil, err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(absolute))))
	return fmt.Sprintf(`\\.\pipe\my-credcache-%s-%x`, u.User.Sid.String(), sum[:16]), u.User.Sid, nil
}

func dialBroker(path string) (net.Conn, error) {
	name, sid, err := pipeIdentity(path)
	if err != nil {
		return nil, err
	}
	timeout := time.Second
	conn, err := winio.DialPipe(name, &timeout)
	if err != nil {
		return nil, err
	}
	// Check the owner of this exact kernel object before transmitting protocol
	// data. Another user can reserve a predictable name but cannot assign our SID.
	fd, ok := conn.(interface{ Fd() uintptr })
	if ok {
		sd, e := windows.GetSecurityInfo(windows.Handle(fd.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
		if e == nil {
			owner, _, e := sd.Owner()
			if e == nil && owner.Equals(sid) {
				return conn, nil
			}
		}
	}
	conn.Close()
	return nil, errors.New("cannot verify credential broker pipe owner")
}

var getClientPID = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetNamedPipeClientProcessId")

func peerIsCurrentUser(conn net.Conn) bool {
	fd, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return false
	}
	var pid uint32
	r, _, _ := getClientPID.Call(fd.Fd(), uintptr(unsafe.Pointer(&pid)))
	if r == 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var t windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &t) != nil {
		return false
	}
	defer t.Close()
	user, err := t.GetTokenUser()
	if err != nil {
		return false
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && me.User.Sid.Equals(user.User.Sid)
}

func RunBroker(ctx context.Context, home string) error {
	path, err := (&Client{Home: home}).socketPath()
	if err != nil {
		return err
	}
	name, sid, err := pipeIdentity(path)
	if err != nil {
		return err
	}
	// go-winio rejects remote clients and opens client handles at anonymous
	// impersonation level. Protect the DACL and set the owner explicitly.
	descriptor := "O:" + sid.String() + "D:P(A;;GA;;;" + sid.String() + ")"
	ln, err := winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: descriptor})
	if err != nil {
		return err
	}
	defer ln.Close()
	return NewServer().Serve(ctx, ln)
}

func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
}
func isNotRunning(err error) bool {
	return errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND)
}
