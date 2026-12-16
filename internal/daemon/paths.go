package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/caanmert/ai-session-tool/internal/meta"
)

// Files in the daemon's folder.
const (
	socketName = "daemon.sock"
	lockName   = "daemon.lock"
	logName    = "daemon.log"
)

// maxSocketPath is the longest Unix socket path every supported system
// accepts (macOS allows 104 bytes including the terminating zero).
const maxSocketPath = 103

// DefaultDir is the daemon's folder: daemon in ais's data folder, which
// honors AIS_DATA_DIR. It is kept, unlike $XDG_RUNTIME_DIR, which logout
// removes.
func DefaultDir() (string, error) {
	data, err := meta.DefaultDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(data, "daemon"), nil
}

// SocketPath is the daemon's socket in dir.
func SocketPath(dir string) string { return filepath.Join(dir, socketName) }

// LogPath is the daemon's log in dir.
func LogPath(dir string) string { return filepath.Join(dir, logName) }

// prepareDir creates dir for this user alone and refuses one that others
// can reach or that someone else owns.
func prepareDir(dir string) error {
	if len(SocketPath(dir)) > maxSocketPath {
		return fmt.Errorf("the daemon folder %s is too long for a socket; set AIS_DATA_DIR to a shorter folder", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != os.Getuid() {
		return fmt.Errorf("refusing to use %s: another user owns it", dir)
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("refusing to use %s: others can open it: %w", dir, err)
		}
	}
	return nil
}

// errRunning means another daemon holds the lock.
var errRunning = errors.New("a daemon is already running for this user")
