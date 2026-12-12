package telegramdesktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProbeDetectsTDesktopStore(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "key_datas"), []byte("TDF$hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	report := Probe(context.Background(), Options{Path: dir})
	if !report.Accessible {
		t.Fatalf("expected accessible report: %+v", report)
	}
	if report.Store != "tdesktop-binary" {
		t.Fatalf("store = %q, want tdesktop-binary", report.Store)
	}
	if report.TDesktopFiles != 1 {
		t.Fatalf("tdesktop_files = %d, want 1", report.TDesktopFiles)
	}
}

func TestProbeDetectsSQLiteStore(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "messages.sqlite"), []byte("SQLite format 3\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	report := Probe(context.Background(), Options{Path: dir})
	if report.Store != "sqlite" {
		t.Fatalf("store = %q, want sqlite", report.Store)
	}
	if report.SQLiteFiles != 1 {
		t.Fatalf("sqlite_files = %d, want 1", report.SQLiteFiles)
	}
}

func TestProbeDetectsPostboxStore(t *testing.T) {
	dir := t.TempDir()
	lane := filepath.Join(dir, "stable")
	dbDir := filepath.Join(lane, "account-123", "postbox", "db")
	if err := os.MkdirAll(dbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lane, ".tempkeyEncrypted"), []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dbDir, "db_sqlite"), []byte("SQLite format 3\x00"), 0o600); err != nil {
		t.Fatal(err)
	}

	report := Probe(context.Background(), Options{Path: dir})
	if report.Store != "telegram-macos-postbox" {
		t.Fatalf("store = %q, want telegram-macos-postbox", report.Store)
	}
	if report.KeyFiles != 1 {
		t.Fatalf("key_files = %d, want 1", report.KeyFiles)
	}
	if report.PostboxDBs != 1 {
		t.Fatalf("postbox_dbs = %d, want 1", report.PostboxDBs)
	}
	if !LooksLikePostbox(dir) {
		t.Fatal("expected root to look like Postbox")
	}
	if !LooksLikePostbox(lane) {
		t.Fatal("expected lane to look like Postbox")
	}
	if !LooksLikePostbox(filepath.Join(lane, "account-123")) {
		t.Fatal("expected account path to look like Postbox")
	}
}

func TestProbeDetectsUnsupportedPostboxV2(t *testing.T) {
	dir := t.TempDir()
	lane := filepath.Join(dir, "stable")
	account := filepath.Join(lane, "account-123")
	dbDir := filepath.Join(account, "postbox", "db")
	if err := os.MkdirAll(dbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(lane, ".tempkeyEncrypted"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lane, ".tempkeyEncrypted.v2"), make([]byte, 145), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dbDir, "db_sqlite"), []byte("SQLite format 3\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, lane, account} {
		if !LooksLikePostbox(path) {
			t.Errorf("v2 path %q not recognized as Postbox", path)
		}
	}
	for _, path := range []string{dir, lane, account} {
		report := Probe(context.Background(), Options{Path: path})
		if report.Store != "telegram-macos-postbox" || !strings.Contains(report.Note, ".tempkeyEncrypted.v2") {
			t.Fatalf("v2 probe at %q = %+v", path, report)
		}
	}
	if err := ValidateImportIdentity(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "unsupported Telegram for macOS key format .tempkeyEncrypted.v2") {
		t.Fatalf("identity error = %v", err)
	}
}

func TestProbePrefersLegacyPostboxKey(t *testing.T) {
	dir := t.TempDir()
	lane := filepath.Join(dir, "stable")
	account := filepath.Join(lane, "account-123")
	dbDir := filepath.Join(account, "postbox", "db")
	if err := os.MkdirAll(dbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(lane, ".tempkeyEncrypted"), filepath.Join(lane, ".tempkeyEncrypted.v2"), filepath.Join(dbDir, "db_sqlite")} {
		if err := os.WriteFile(path, []byte("synthetic"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{dir, lane, account} {
		report := Probe(context.Background(), Options{Path: path})
		if report.Store != "telegram-macos-postbox" || strings.Contains(report.Note, ".tempkeyEncrypted.v2") {
			t.Fatalf("legacy probe at %q = %+v", path, report)
		}
	}
}

func TestProbeDoesNotAdvertiseAccountWithoutKey(t *testing.T) {
	account := filepath.Join(t.TempDir(), "account-123")
	dbDir := filepath.Join(account, "postbox", "db")
	if err := os.MkdirAll(dbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dbDir, "db_sqlite"), []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	report := Probe(context.Background(), Options{Path: account})
	if report.Store == "telegram-macos-postbox" || strings.Contains(report.Note, "readable locally") {
		t.Fatalf("missing-key probe = %+v", report)
	}
}

func TestProbeDoesNotAdvertiseUnreadablePostbox(t *testing.T) {
	for _, blocked := range []string{"key", "database"} {
		t.Run(blocked, func(t *testing.T) {
			lane := t.TempDir()
			account := filepath.Join(lane, "account-123")
			dbPath := filepath.Join(account, "postbox", "db", "db_sqlite")
			keyPath := filepath.Join(lane, ".tempkeyEncrypted")
			if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{dbPath, keyPath} {
				if err := os.WriteFile(path, []byte("synthetic"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			blockedPath := dbPath
			if blocked == "key" {
				blockedPath = keyPath
			}
			if err := os.Chmod(blockedPath, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(blockedPath, 0o600) })
			if _, err := os.ReadFile(blockedPath); err == nil {
				t.Skip("current user can read permission-restricted files")
			}
			for _, path := range []string{lane, account} {
				report := Probe(t.Context(), Options{Path: path})
				if report.Store == "telegram-macos-postbox" {
					t.Fatalf("unreadable %s probe = %+v", blocked, report)
				}
			}
		})
	}
}
