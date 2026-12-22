package backup

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupDefaultsToLocal(t *testing.T) {
	if got := DefaultConfig().Remote; got != "" {
		t.Fatalf("default remote = %q, want empty", got)
	}
	for _, body := range []string{"", "{}", `{"remote":""}`} {
		path := filepath.Join(t.TempDir(), "backup.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil || cfg.Remote != "" {
			t.Fatalf("load %q: remote=%q, error=%v", body, cfg.Remote, err)
		}
	}
}

func TestBackupInitWithoutRemote(t *testing.T) {
	root := t.TempDir()
	opts := Options{ConfigPath: filepath.Join(root, "backup.json"), Repo: filepath.Join(root, "repo"), Identity: filepath.Join(root, "age.key"), Push: true}
	cfg, _, err := Init(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Remote != "" {
		t.Fatalf("remote = %q, want empty", cfg.Remote)
	}
	if remotes := auditGitBytes(t, cfg.Repo, "remote"); len(remotes) != 0 {
		t.Fatalf("unexpected remotes: %s", remotes)
	}
}

func TestSavedBackupRemoteIsPreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.json")
	body := []byte(`{"remote":"https://example.invalid/personal-backup.git"}`)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil || cfg.Remote != "https://example.invalid/personal-backup.git" {
		t.Fatalf("remote=%q, error=%v", cfg.Remote, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(body, after) {
		t.Fatal("loading rewrote saved config")
	}
}

func TestBackupPushWithoutRemoteStaysLocal(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	trace := filepath.Join(root, "git.trace")
	t.Setenv("GIT_TRACE", trace)
	opts := Options{ConfigPath: filepath.Join(root, "backup.json"), Repo: filepath.Join(root, "repo"), Identity: filepath.Join(root, "age.key"), Push: true}
	if _, _, err := Init(ctx, opts); err != nil {
		t.Fatal(err)
	}
	st := openFixtureStore(t, "local.db")
	for _, tag := range []string{"", "snapshot/local"} {
		opts.Tag = tag
		result, err := Push(ctx, st, opts)
		if err != nil {
			t.Fatal(err)
		}
		if result.Pushed || result.Tag != tag {
			t.Fatalf("unexpected local result: %+v", result)
		}
	}
	if got := strings.TrimSpace(string(auditGitBytes(t, opts.Repo, "tag", "--list"))); got != "snapshot/local" {
		t.Fatalf("local tag=%q", got)
	}
	logs, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	for _, transport := range []string{"git clone", "git fetch", "git push", "git ls-remote", "upload-pack", "receive-pack"} {
		if bytes.Contains(logs, []byte(transport)) {
			t.Fatalf("local backup attempted transport %q", transport)
		}
	}
}

func TestBackupUsesExistingOriginWithoutSavedRemote(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	runGit(t, root, "init", "--bare", remote)
	opts := Options{ConfigPath: filepath.Join(root, "backup.json"), Repo: filepath.Join(root, "repo"), Identity: filepath.Join(root, "age.key"), Remote: remote}
	cfg, _, err := Init(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Remote = ""
	if err := SaveConfig(opts.ConfigPath, cfg); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(opts.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	opts.Remote = ""
	opts.Push = true
	st := openFixtureStore(t, "origin.db")
	for _, tag := range []string{"", "snapshot/origin"} {
		opts.Tag = tag
		result, err := Push(ctx, st, opts)
		if err != nil || !result.Pushed {
			t.Fatalf("origin push=%+v, error=%v", result, err)
		}
	}
	if !bytes.Equal(auditGitBytes(t, opts.Repo, "rev-parse", "HEAD"), auditGitBytes(t, remote, "rev-parse", "refs/heads/main")) {
		t.Fatal("origin did not receive snapshot")
	}
	if got := strings.TrimSpace(string(auditGitBytes(t, opts.Repo, "remote", "get-url", "origin"))); got != remote {
		t.Fatalf("origin changed to %q", got)
	}
	after, err := os.ReadFile(opts.ConfigPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("push rewrote saved config")
	}
}

func TestBackupInitAddsFirstExplicitRemote(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	runGit(t, root, "init", "--bare", remote)
	opts := Options{ConfigPath: filepath.Join(root, "backup.json"), Repo: filepath.Join(root, "repo"), Identity: filepath.Join(root, "age.key")}
	if _, _, err := Init(ctx, opts); err != nil {
		t.Fatal(err)
	}
	st := openFixtureStore(t, "local.db")
	if _, err := Push(ctx, st, opts); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	opts.Remote = "./remote.git"
	if _, _, err := Init(ctx, opts); err != nil {
		t.Fatal(err)
	}
	if refs := auditGitBytes(t, remote, "for-each-ref"); len(refs) != 0 {
		t.Fatal("init with --no-push published local history")
	}
	if got := strings.TrimSpace(string(auditGitBytes(t, opts.Repo, "remote", "get-url", "origin"))); !pathsAlias(got, remote) || !filepath.IsAbs(got) {
		t.Fatalf("origin after explicit init = %q, want absolute %q", got, remote)
	}
	opts.Remote = ""
	opts.Push = true
	result, err := Push(ctx, st, opts)
	if err != nil || !result.Pushed {
		t.Fatalf("push after explicit init: %+v, %v", result, err)
	}
	if !bytes.Equal(auditGitBytes(t, opts.Repo, "rev-parse", "HEAD"), auditGitBytes(t, remote, "rev-parse", "refs/heads/main")) {
		t.Fatal("origin did not receive the local backup")
	}
	runGit(t, opts.Repo, "remote", "remove", "origin")
	opts.Push = false
	if _, _, err := Init(ctx, opts); err != nil {
		t.Fatal(err)
	}
	if got := auditGitBytes(t, opts.Repo, "remote"); len(got) != 0 {
		t.Fatal("saved configuration recreated a removed origin")
	}
	opts.Push = true
	if _, err := Push(ctx, st, opts); err == nil || !strings.Contains(err.Error(), "backup init --remote") {
		t.Fatalf("push without origin should explain how to reconnect: %v", err)
	}
}

func TestBackupReadsDoNotInitializeMissingRepo(t *testing.T) {
	root := t.TempDir()
	opts := Options{ConfigPath: filepath.Join(root, "backup.json"), Repo: filepath.Join(root, "repo")}
	if _, _, err := Status(t.Context(), opts); err == nil {
		t.Fatal("status succeeded without a backup")
	}
	if snapshots, _, err := Snapshots(t.Context(), opts); err != nil || len(snapshots) != 0 {
		t.Fatalf("snapshots without a backup: %v, %v", snapshots, err)
	}
	db := filepath.Join(root, "destination.db")
	for _, ref := range []string{"", "HEAD"} {
		opts.Restore, opts.Ref = true, ref
		if _, err := Pull(t.Context(), db, opts); err == nil {
			t.Fatal("pull succeeded without a backup")
		}
	}
	if _, err := os.Stat(opts.Repo); !os.IsNotExist(err) {
		t.Fatalf("read commands created the backup checkout: %v", err)
	}
}

func TestCopiedSnapshotReadableWithSavedRemote(t *testing.T) {
	root := t.TempDir()
	opts := Options{ConfigPath: filepath.Join(root, "backup.json"), Repo: filepath.Join(root, "repo"), Identity: filepath.Join(root, "age.key")}
	cfg, _, err := Init(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Push(t.Context(), openFixtureStore(t, "source.db"), opts); err != nil {
		t.Fatal(err)
	}
	cfg.Remote = filepath.Join(root, "offline.git")
	if err := SaveConfig(opts.ConfigPath, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(opts.Repo, ".git"), filepath.Join(root, "original.git")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Status(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	opts.Restore = true
	if _, err := Pull(t.Context(), filepath.Join(root, "restore.db"), opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(opts.Repo, ".git")); !os.IsNotExist(err) {
		t.Fatalf("read initialized a checkout: %v", err)
	}
}

func TestInitRemoteKeepsGitURLs(t *testing.T) {
	for _, remote := range []string{"https://example.invalid/backups.git", "git@example.invalid:owner/backup.git", "ssh://example.invalid/backup.git", "file:///tmp/backup.git"} {
		if got, err := resolveInitRemote(remote); err != nil || got != remote {
			t.Fatalf("resolve %q = %q, %v", remote, got, err)
		}
	}
}
