package securefs

import (
	"os"
	"path/filepath"

	e "github.com/angelmsger/wecom-chat-cli/pkg/errors"
	"golang.org/x/sys/unix"
)

// LockPrivate opens and exclusively locks a private 0600 regular file with a
// single hard link (st.Nlink == 1), refusing symlinks and foreign owners.
func LockPrivate(path string) (*os.File, error) {
	if err := Directory(filepath.Dir(path), true, false); err != nil {
		return nil, err
	}
	fd, err := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), filepath.Base(path))
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0077 != 0 || st.Nlink != 1 || int(st.Uid) != os.Geteuid() {
		_ = f.Close()
		return nil, e.New(e.CategoryConfig, "UNSAFE_FILE", "Use a private single-link regular lock file owned by this service.")
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// EnsurePrivateDir creates path with 0700 mode if missing and verifies its full
// ancestor chain using strict Directory checks.
func EnsurePrivateDir(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", e.New(e.CategoryConfig, "UNSAFE_PATH", "Invalid private directory path.")
	}
	abs = filepath.Clean(abs)
	ancestor := abs
	for {
		_, err := os.Lstat(ancestor)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return "", e.New(e.CategoryConfig, "UNSAFE_PATH", "Cannot inspect private directory ancestry.")
		}
		ancestor = filepath.Dir(ancestor)
	}
	if err := Directory(ancestor, false, true); err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0700); err != nil {
		return "", e.New(e.CategoryConfig, "UNSAFE_PATH", "Could not create private directory.")
	}
	if err := Directory(abs, true, false); err != nil {
		return "", err
	}
	return abs, nil
}

// WriteAtomic writes data to path atomically with 0600 permissions inside an
// already validated private directory, fsyncing both the file and parent dir.
func WriteAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := Directory(dir, true, false); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	_ = d.Close()
	return err
}
