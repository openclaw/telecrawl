package telegramdesktop_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/telecrawl/internal/cli"
	"github.com/openclaw/telecrawl/internal/store"
	"github.com/openclaw/telecrawl/internal/telegramdesktop"
)

func TestRestoreRejectsBlankSelectors(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	source, _, _ := telegramdesktop.MakePostboxFixture(t)
	archive := filepath.Join(home, "snapshot.db")
	for _, args := range [][]string{
		{"import", "--path", source},
		{"backup", "init", "--no-push"},
		{"backup", "push", "--no-push"},
	} {
		if err := cli.Run(t.Context(), append([]string{"--db", archive}, args...), io.Discard, io.Discard); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	for _, option := range []string{"--chat", "--ref", "--repo", "--config", "--identity", "--remote"} {
		t.Run(option, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "destination.db")
			st, err := store.Open(t.Context(), db)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(100, 0).UTC()
			err = st.ReplaceAll(t.Context(), store.ImportStats{SourceIdentity: "synthetic:destination", FinishedAt: now}, nil, nil, nil, nil, nil, []store.Message{
				{SourcePK: 1, ChatJID: "1", MessageID: "1", Timestamp: now, Text: "first"},
				{SourcePK: 2, ChatJID: "2", MessageID: "2", Timestamp: now, Text: "second"},
			})
			if closeErr := st.Close(); closeErr != nil || err != nil {
				t.Fatalf("seed archive: %v, close: %v", err, closeErr)
			}
			before, err := os.ReadFile(db)
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"--db", db, "backup", "pull"}
			if option == "--chat" {
				args = []string{"--db", db, "import", "--path", source}
			}
			err = cli.Run(t.Context(), append(args, "--restore", option, ""), io.Discard, io.Discard)
			if cli.ExitCode(err) != 2 || !strings.Contains(err.Error(), option) {
				t.Errorf("expected usage error naming %s, got %v", option, err)
			}
			if after, err := os.ReadFile(db); err != nil || !bytes.Equal(before, after) {
				t.Fatalf("restore changed the destination archive: %v", err)
			}
		})
	}
}
