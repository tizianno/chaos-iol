package report

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Writer writes report files inside one directory opened with os.OpenRoot.
type Writer struct {
	dir  string
	root *os.Root
}

// NewWriter opens the report directory. Every later write goes through it.
func NewWriter(dir string) (*Writer, error) {
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "chaos-iol")
	}
	cleanDir := filepath.Clean(dir)
	if err := os.MkdirAll(cleanDir, 0700); err != nil {
		return nil, fmt.Errorf("creating report directory %s: %w", cleanDir, err)
	}

	root, err := os.OpenRoot(cleanDir)
	if err != nil {
		return nil, fmt.Errorf("opening root directory %s: %w", cleanDir, err)
	}

	return &Writer{
		dir:  cleanDir,
		root: root,
	}, nil
}

// Close closes the underlying root handle.
func (w *Writer) Close() error {
	if w.root != nil {
		return w.root.Close()
	}
	return nil
}

// Write creates name inside the report directory and returns its path. An
// existing file is an error unless force is true.
func (w *Writer) Write(name string, html []byte, force bool) (string, error) {
	if name == "" {
		return "", errors.New("report filename cannot be empty")
	}
	if strings.ContainsAny(name, "/\\") || name == ".." || strings.HasPrefix(name, "../") {
		return "", fmt.Errorf("invalid report filename %q: path separators and escapes are not allowed", name)
	}

	if !force {
		f, err := w.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return "", fmt.Errorf("creating report file %s: %w", name, err)
		}
		writeErr := writeAndClose(f, html)
		if writeErr != nil {
			_ = w.root.Remove(name)
			return "", writeErr
		}
		return filepath.Join(w.dir, name), nil
	}

	// Force overwrite: write to temp file inside root and atomic rename
	tempName := fmt.Sprintf(".tmp-%d-%s", time.Now().UnixNano(), name)
	f, err := w.root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", fmt.Errorf("creating temporary report file %s: %w", tempName, err)
	}

	if writeErr := writeAndClose(f, html); writeErr != nil {
		_ = w.root.Remove(tempName)
		return "", writeErr
	}

	if err := w.root.Rename(tempName, name); err != nil {
		_ = w.root.Remove(tempName)
		return "", fmt.Errorf("renaming %s to %s: %w", tempName, name, err)
	}

	return filepath.Join(w.dir, name), nil
}

func writeAndClose(f *os.File, data []byte) error {
	_, err := f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
