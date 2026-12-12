package report

import "errors"

// Writer writes report files inside one directory opened with os.OpenRoot.
type Writer struct{}

// NewWriter opens the report directory. Every later write goes through it.
func NewWriter(dir string) (*Writer, error) {
	return nil, errors.New("not implemented")
}

// Write creates name inside the report directory and returns its path. An
// existing file is an error unless force is true.
func (w *Writer) Write(name string, html []byte, force bool) (string, error) {
	return "", errors.New("not implemented")
}
