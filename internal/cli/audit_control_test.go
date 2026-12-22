package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openclaw/telecrawl/internal/backup"
)

func TestAuditImportChecksNativeIdentityBeforeCreatingArchive(t *testing.T) {
	source := t.TempDir()
	lane := filepath.Join(source, "stable")
	nativeDB := filepath.Join(lane, "account-123", "postbox", "db", "db_sqlite")
	if err := os.MkdirAll(filepath.Dir(nativeDB), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nativeDB, []byte("synthetic unreadable database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lane, ".tempkeyEncrypted"), []byte("invalid synthetic key"), 0o600); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	dbPath := filepath.Join(parent, "not-created", "archive.db")
	var stdout, stderr bytes.Buffer
	if err := Run(context.Background(), []string{"--db", dbPath, "import", "--path", source}, &stdout, &stderr); err == nil {
		t.Fatal("accepted a native source without verified identity")
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatalf("identity preflight wrote archive directories: %v %v", entries, err)
	}
}

func TestAuditMetadataUsesBackupConfigPath(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if got, want := controlManifest().Paths.DefaultConfig, backup.DefaultConfigPath(); got != want {
		t.Fatalf("config path = %q, want %q", got, want)
	}
}

func TestImportRejectsPostboxV2BeforeArchiveWrites(t *testing.T) {
	source := t.TempDir()
	lane := filepath.Join(source, "stable")
	nativeDB := filepath.Join(lane, "account-123", "postbox", "db", "db_sqlite")
	if err := os.MkdirAll(filepath.Dir(nativeDB), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nativeDB, []byte("synthetic database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(lane, ".tempkeyEncrypted"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lane, ".tempkeyEncrypted.v2"), make([]byte, 145), 0o600); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	dbPath := filepath.Join(parent, "not-created", "archive.db")
	var stdout, stderr bytes.Buffer
	err := Run(t.Context(), []string{"--db", dbPath, "import", "--path", source}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "unsupported Telegram for macOS key format .tempkeyEncrypted.v2") {
		t.Fatalf("import error = %v", err)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatalf("unsupported import wrote archive directories: %v %v", entries, err)
	}
}

func TestImportChecksSourceDirectoryBeforeOpeningArchive(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{filepath.Join(root, "missing"), file} {
		t.Run(filepath.Base(source), func(t *testing.T) {
			parent := t.TempDir()
			dbPath := filepath.Join(parent, "archive", "telecrawl.db")
			var stdout, stderr bytes.Buffer
			err := Run(t.Context(), []string{"--source", source, "--db", dbPath, "import", "--restore"}, &stdout, &stderr)
			if err == nil {
				t.Fatal("accepted a missing or non-directory source")
			}
			if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
				t.Fatalf("failed source check wrote archive directories: %v %v", entries, err)
			}
		})
	}
}
