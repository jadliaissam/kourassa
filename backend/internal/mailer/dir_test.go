package mailer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDirWritesOneFilePerEmail(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mail")
	d, err := NewDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Send(context.Background(), Message{To: "a@example.test", Subject: "S", Text: "T", HTML: "<p>H</p>", Template: "invite", Locale: "ar"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Send(context.Background(), Message{To: "not an address"}); err == nil {
		t.Error("an invalid recipient was written")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("%d files, want 1", len(entries))
	}
	info, _ := entries[0].Info()
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
	b, _ := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	var f File
	if err := json.Unmarshal(b, &f); err != nil || f.To != "a@example.test" || f.Template != "invite" || f.Locale != "ar" || f.HTML != "<p>H</p>" {
		t.Errorf("file %s: %+v %v", b, f, err)
	}
}
