package mailer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

// Dir is the MAILER=dir mailer, a local mail catcher for development and the
// end-to-end tests: each email becomes a JSON file in a directory (mode 0600;
// bodies carry invite links). Never use it in production.
type Dir struct{ path string }

// NewDir returns a Dir writing into path, created if missing.
func NewDir(path string) (*Dir, error) {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, fmt.Errorf("mailer: MAILER_DIR: %w", err)
	}
	return &Dir{path: path}, nil
}

// File is the content of one email file.
type File struct {
	To       string    `json:"to"`
	Subject  string    `json:"subject"`
	Text     string    `json:"text"`
	HTML     string    `json:"html"`
	Template string    `json:"template"`
	Locale   string    `json:"locale"`
	SentAt   time.Time `json:"sent_at"`
}

// Send implements Mailer: write to a temporary name, then rename, so a reader
// never sees half a file. Names sort by time.
func (d *Dir) Send(_ context.Context, msg Message) error {
	if _, err := ParseRecipient(msg.To); err != nil {
		return &PermanentError{err}
	}
	now := time.Now().UTC()
	b, err := json.MarshalIndent(File{msg.To, msg.Subject, msg.Text, msg.HTML, msg.Template, msg.Locale, now}, "", "  ")
	if err != nil {
		return err
	}
	name := now.Format("20060102T150405.000000000Z") + "-" + uuid.NewString()[:8] + ".json"
	tmp := filepath.Join(d.path, "."+name)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(d.path, name))
}
