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
