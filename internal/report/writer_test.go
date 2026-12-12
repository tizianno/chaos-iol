package report

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriter_CreateAndForce(t *testing.T) {
	dir := t.TempDir()

	w, err := NewWriter(dir)
	if err != nil {
		t.Fatalf("NewWriter failed: %v", err)
	}
	defer w.Close()

	content1 := []byte("<html><body>Report 1</body></html>")
	content2 := []byte("<html><body>Report 2</body></html>")

	// First write should succeed
	path, err := w.Write("report1.html", content1, false)
	if err != nil {
		t.Fatalf("Write(report1.html, force=false) failed: %v", err)
	}

	if filepath.Dir(path) != dir {
		t.Errorf("written path %q not in %q", path, dir)
	}

	read1, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read created report file: %v", err)
	}
	if string(read1) != string(content1) {
		t.Errorf("content = %q; want %q", string(read1), string(content1))
	}

	// Second write with force=false should fail (file exists)
	_, err = w.Write("report1.html", content2, false)
	if err == nil {
		t.Error("Write(report1.html, force=false) should fail when file exists, got nil error")
	}

	// Write with force=true should succeed and overwrite
	path2, err := w.Write("report1.html", content2, true)
	if err != nil {
		t.Fatalf("Write(report1.html, force=true) failed: %v", err)
	}

	read2, err := os.ReadFile(path2)
	if err != nil {
		t.Fatalf("failed to read overwritten report file: %v", err)
	}
	if string(read2) != string(content2) {
		t.Errorf("content = %q; want %q", string(read2), string(content2))
	}
}

func TestWriter_PathEscape(t *testing.T) {
	dir := t.TempDir()

	w, err := NewWriter(dir)
	if err != nil {
		t.Fatalf("NewWriter failed: %v", err)
	}
	defer w.Close()

	escapeNames := []string{
		"../escape.html",
		"..",
		"sub/dir.html",
		"sub\\dir.html",
		"",
	}

	for _, name := range escapeNames {
		t.Run("name="+name, func(t *testing.T) {
			_, err := w.Write(name, []byte("content"), false)
			if err == nil {
				t.Errorf("Write(%q) succeeded; want error for path escape/invalid name", name)
			}
		})
	}
}

// Rejecting names with a slash does not exercise os.Root. A symlink that is
// already inside the directory and points outside does.
func TestWriter_DoesNotFollowSymlinkOutside(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "victim.txt")
	if err := os.WriteFile(outside, []byte("original"), 0o600); err != nil {
		t.Fatalf("WriteFile(victim) error = %v; want nil", err)
	}
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "link.html")); err != nil {
		t.Fatalf("Symlink() error = %v; want nil", err)
	}
	w, err := NewWriter(dir)
	if err != nil {
		t.Fatalf("NewWriter() error = %v; want nil", err)
	}
	defer w.Close()

	if _, err := w.Write("link.html", []byte("PWNED"), false); err == nil {
		t.Error("Write(link.html, force=false) error = nil; want an error for an existing name")
	}
	if _, err := w.Write("link.html", []byte("PWNED"), true); err != nil {
		t.Fatalf("Write(link.html, force=true) error = %v; want nil", err)
	}
	if got, _ := os.ReadFile(outside); string(got) != "original" {
		t.Errorf("file outside the report directory = %q; want it untouched", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "link.html")); string(got) != "PWNED" {
		t.Errorf("link.html inside the report directory = %q; want the new report", got)
	}
}

func TestWriter_ForceLeavesNoTempFileAndKeepsPrivateMode(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWriter(dir)
	if err != nil {
		t.Fatalf("NewWriter() error = %v; want nil", err)
	}
	defer w.Close()
	for _, force := range []bool{false, true} {
		if _, writeErr := w.Write("r.html", []byte("x"), force); writeErr != nil {
			t.Fatalf("Write(force=%v) error = %v; want nil", force, writeErr)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("report directory has %d entries (%v); want only r.html", len(entries), err)
	}
	info, err := entries[0].Info()
	if err != nil {
		t.Fatalf("Info() error = %v; want nil", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("report file mode = %v; want 0600", info.Mode().Perm())
	}
}
