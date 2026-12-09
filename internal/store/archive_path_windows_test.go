package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReadOnlyResolvesDirectoryJunction(t *testing.T) {
	base := t.TempDir()
	target := t.TempDir()
	child := filepath.Join(target, "child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{filepath.Join(base, "archive.db"): "wrong", filepath.Join(target, "archive.db"): "selected"} {
		st := openTestStore(t, path)
		if _, err := st.db.Exec(`insert into messages(event_id,source_pk,chat_jid,msg_id,ts,from_me,text) values('event',1,'100','1',1,0,?)`, text); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(base, "alias")
	if output, err := exec.Command("cmd", "/c", "mklink", "/J", alias, child).CombinedOutput(); err != nil {
		t.Fatalf("create test junction: %v: %s", err, output)
	}
	reader, err := OpenReadOnly(t.Context(), alias+`\..\archive.db`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	message, _, err := reader.ExactRecord(t.Context(), "event", 0, 0, "")
	if err != nil || message.Text != "selected" {
		t.Fatalf("junction selected wrong archive: %#v, %v", message, err)
	}
}
