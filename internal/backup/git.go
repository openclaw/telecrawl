package backup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	ckbackup "github.com/openclaw/crawlkit/backup"
	"github.com/openclaw/crawlkit/mirror"
)

func mirrorOptions(cfg Config) mirror.Options {
	return mirror.Options{RepoPath: cfg.Repo, Remote: cfg.Remote, Branch: "main"}
}

// The boolean reports whether Git can provide a snapshot. A copied
// manifest without a checkout stays local even if a remote was saved.
func syncOptions(cfg Config) (mirror.Options, bool) {
	opts := mirrorOptions(cfg)
	if _, err := os.Stat(filepath.Join(cfg.Repo, ".git")); !os.IsNotExist(err) {
		opts.Remote = ""
		return opts, true
	}
	if strings.TrimSpace(opts.Remote) == "" {
		return opts, false
	}
	_, err := os.Stat(filepath.Join(cfg.Repo, "manifest.json"))
	return opts, os.IsNotExist(err)
}

func ensureRepo(ctx context.Context, cfg Config) error {
	if strings.TrimSpace(cfg.Repo) == "" {
		return fmt.Errorf("backup repo path is required")
	}
	opts, _ := syncOptions(cfg)
	err := mirror.SyncCurrentForWrite(ctx, opts)
	if err == nil || opts.Remote == "" {
		return err
	}
	if _, statErr := os.Stat(filepath.Join(cfg.Repo, ".git")); statErr == nil {
		return err
	}
	local := opts
	local.Remote = ""
	if initErr := mirror.EnsureRepo(ctx, local); initErr != nil {
		return fmt.Errorf("initialize backup repo after clone failed: %w", initErr)
	}
	if remoteErr := mirror.EnsureRemote(ctx, opts); remoteErr != nil {
		return fmt.Errorf("configure backup remote after clone failed: %w", remoteErr)
	}
	return nil
}

func ensureRepoForWrite(ctx context.Context, cfg Config) error {
	if _, err := os.Stat(filepath.Join(cfg.Repo, ".git")); err == nil {
		return nil
	}
	return ensureRepo(ctx, cfg)
}

func ensureRepoForRead(ctx context.Context, cfg Config, ref string) error {
	opts, available := syncOptions(cfg)
	if strings.TrimSpace(ref) != "" {
		if !available {
			return fmt.Errorf("historical backup requires a Git checkout or remote")
		}
		return mirror.Fetch(ctx, opts)
	}
	if !available {
		// A copied snapshot can be read directly, without running git init.
		return nil
	}
	return mirror.SyncCurrentForWrite(ctx, opts)
}

func resolveInitRemote(remote string) (string, error) {
	if strings.TrimSpace(remote) == "" || filepath.IsAbs(remote) {
		return remote, nil
	}
	// Git treats a colon before the first slash as a URL or SSH-style remote.
	prefix, _, colon := strings.Cut(remote, ":")
	if colon && !strings.Contains(filepath.ToSlash(prefix), "/") && filepath.VolumeName(remote) == "" {
		return remote, nil
	}
	return resolvedPath(remote)
}

func addInitialOrigin(ctx context.Context, repo, remote string) error {
	if strings.TrimSpace(remote) == "" {
		return nil
	}
	present, err := hasOrigin(ctx, repo)
	if err != nil || present {
		return err
	}
	// Only an explicit init --remote may attach an existing local backup.
	_, err = scopeGit(ctx, repo, "remote", "add", "--", "origin", remote)
	if err != nil {
		return fmt.Errorf("add backup origin: %w", err)
	}
	return nil
}

// HasRemote reports whether a saved/explicit remote or an existing origin is configured.
// Existing origins remain authoritative and are never rewritten here.
func HasRemote(ctx context.Context, cfg Config) (bool, error) {
	if strings.TrimSpace(cfg.Remote) != "" {
		return true, nil
	}
	return hasOrigin(ctx, cfg.Repo)
}

func hasOrigin(ctx context.Context, repo string) (bool, error) {
	remotes, err := scopeGit(ctx, repo, "remote")
	if err != nil {
		return false, err
	}
	return slices.Contains(strings.Fields(string(remotes)), "origin"), nil
}

func commitAndPush(ctx context.Context, cfg Config, message string, push bool, manifests ...ckbackup.Manifest) (bool, error) {
	paths, err := ownedCommitPaths(ctx, cfg, manifests...)
	if err != nil {
		return false, err
	}
	if err := prepareOwnedDeletions(ctx, cfg.Repo, paths); err != nil {
		return false, err
	}
	changed, err := mirror.CommitPaths(ctx, mirrorOptions(cfg), message, paths)
	if err != nil || !push {
		return changed, err
	}
	hasRemote, err := HasRemote(ctx, cfg)
	if err != nil || !hasRemote {
		return changed, err
	}
	if err := verifyPendingHistory(ctx, cfg); err != nil {
		return changed, err
	}
	return changed, mirror.PushAtomic(ctx, mirrorOptions(cfg), "HEAD")
}

func prepareOwnedDeletions(ctx context.Context, repo string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := append([]string{"--literal-pathspecs", "diff", "--cached", "--name-only", "--diff-filter=D", "-z", "--"}, paths...)
	deleted, err := scopeGit(ctx, repo, args...)
	if err != nil {
		return err
	}
	var specs []string
	for _, name := range strings.Split(string(deleted), "\x00") {
		if name != "" {
			specs = append(specs, ":(literal)"+name)
		}
	}
	if len(specs) == 0 {
		return nil
	}
	// The pinned CommitPaths stages by pathname, which requires deleted paths
	// to remain in the index. Only restore owned index entries, not file bytes.
	args = append([]string{"restore", "--source=HEAD", "--staged", "--"}, specs...)
	_, err = scopeGit(ctx, repo, args...)
	return err
}
