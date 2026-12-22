package backup

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	ckbackup "github.com/openclaw/crawlkit/backup"
	"github.com/openclaw/crawlkit/mirror"
	"github.com/openclaw/telecrawl/internal/store"
)

const formatVersion = ckbackup.FormatVersion

type Manifest struct {
	Format     int                  `json:"format"`
	Encrypted  bool                 `json:"encrypted"`
	Exported   time.Time            `json:"exported"`
	Recipients []string             `json:"recipients,omitempty"`
	Counts     Counts               `json:"counts"`
	Shards     []ShardEntry         `json:"shards"`
	Files      []ckbackup.FileEntry `json:"files,omitempty"`
}

type Counts struct {
	Metadata     int `json:"archive_metadata,omitempty"`
	Contacts     int `json:"contacts"`
	Chats        int `json:"chats"`
	Folders      int `json:"folders"`
	FolderChats  int `json:"folder_chats"`
	Groups       int `json:"groups"`
	Participants int `json:"participants"`
	Topics       int `json:"topics"`
	Messages     int `json:"messages"`
	Revisions    int `json:"message_revisions"`
}

type archiveMetadata struct {
	SourceIdentity string `json:"source_identity"`
}

type ShardEntry = ckbackup.ShardEntry

type Result struct {
	Pushed    bool   `json:"pushed"`
	Repo      string `json:"repo"`
	Changed   bool   `json:"changed"`
	Encrypted bool   `json:"encrypted"`
	Shards    int    `json:"shards"`
	Messages  int    `json:"messages"`
	Ref       string `json:"ref,omitempty"`
	Tag       string `json:"tag,omitempty"`
	Mode      string `json:"mode,omitempty"`
}

func Init(ctx context.Context, opts Options) (Config, string, error) {
	remote, err := resolveInitRemote(opts.Remote)
	if err != nil {
		return Config{}, "", err
	}
	opts.Remote = remote
	cfg, err := ResolveOptions(opts)
	if err != nil {
		return Config{}, "", err
	}
	if err := validateWriteLayout(cfg, opts); err != nil {
		return Config{}, "", err
	}
	if err := validateOwnedFiles(cfg, []string{"README.md", "manifest.json"}); err != nil {
		return Config{}, "", err
	}
	recipient, err := ckbackup.EnsureIdentity(cfg.Identity)
	if err != nil {
		return Config{}, "", err
	}
	// Creation exposes filesystem aliases (including case-equivalent names).
	// Recheck before saving config or initializing a publication repository.
	if err := validateWriteLayout(cfg, opts); err != nil {
		return Config{}, "", err
	}
	if len(cfg.Recipients) == 0 {
		cfg.Recipients = []string{recipient}
	}
	if err := SaveConfig(opts.ConfigPath, cfg); err != nil {
		return Config{}, "", err
	}
	if err := validateWriteLayout(cfg, opts); err != nil {
		return Config{}, "", err
	}
	if err := ensureRepoForWrite(ctx, cfg); err != nil {
		return Config{}, "", err
	}
	if err := addInitialOrigin(ctx, cfg.Repo, opts.Remote); err != nil {
		return Config{}, "", err
	}
	if err := validateOwnedFiles(cfg, []string{"README.md", "manifest.json"}); err != nil {
		return Config{}, "", err
	}
	if err := writeBackupReadme(cfg.Repo); err != nil {
		return Config{}, "", err
	}
	_, err = commitAndPush(ctx, cfg, "docs: describe encrypted telecrawl backup", opts.Push)
	return cfg, recipient, err
}

func Push(ctx context.Context, st *store.Store, opts Options) (Result, error) {
	cfg, err := ResolveOptions(opts)
	if err != nil {
		return Result{}, err
	}
	opts.ArchivePath = st.Path()
	if err := validateWriteLayout(cfg, opts); err != nil {
		return Result{}, err
	}
	if len(cfg.Recipients) == 0 {
		recipient, err := ckbackup.RecipientFromIdentity(cfg.Identity)
		if err != nil {
			return Result{}, err
		}
		cfg.Recipients = []string{recipient}
	}
	if err := ensureRepoForWrite(ctx, cfg); err != nil {
		return Result{}, err
	}
	if err := mirror.ValidateTag(ctx, mirrorOptions(cfg), opts.Tag); err != nil {
		return Result{}, err
	}
	if err := validateOwnedFiles(cfg, []string{"manifest.json"}); err != nil {
		return Result{}, err
	}
	oldManifest, err := readManifest(cfg.Repo)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Result{}, err
	}
	if err == nil && (oldManifest.Format != formatVersion || !oldManifest.Encrypted) {
		return Result{}, errors.New("previous backup is not a supported encrypted snapshot")
	}
	if err := validateSnapshotInputs(ctx, cfg, toCrawlkitManifest(oldManifest)); err != nil {
		return Result{}, err
	}
	if err := writeBackupReadme(cfg.Repo); err != nil {
		return Result{}, err
	}
	data, err := st.ExportAll(ctx)
	if err != nil {
		return Result{}, err
	}
	manifest, err := writeSnapshot(ctx, cfg, data, oldManifest)
	if err != nil {
		return Result{}, err
	}
	hasRemote, err := HasRemote(ctx, cfg)
	if err != nil {
		return Result{}, err
	}
	push := opts.Push && hasRemote
	pushWithTag := push && strings.TrimSpace(opts.Tag) != ""
	changed, err := commitAndPush(ctx, cfg, "sync: update encrypted telecrawl backup", push && !pushWithTag, toCrawlkitManifest(oldManifest), toCrawlkitManifest(manifest))
	if err != nil {
		return Result{}, err
	}
	if pushWithTag {
		if err := verifyPendingHistory(ctx, cfg); err != nil {
			return Result{}, err
		}
	}
	tag, err := mirror.CreateImmutableTag(ctx, mirrorOptions(cfg), opts.Tag)
	if err != nil {
		return Result{}, err
	}
	if pushWithTag {
		if err := mirror.PushAtomic(ctx, mirrorOptions(cfg), "HEAD", "refs/tags/"+tag); err != nil {
			return Result{}, err
		}
	}
	return Result{Pushed: push, Repo: cfg.Repo, Changed: changed, Encrypted: true, Shards: len(manifest.Shards), Messages: manifest.Counts.Messages, Tag: tag}, nil
}

func Pull(ctx context.Context, dbPath string, opts Options) (Result, error) {
	if strings.TrimSpace(opts.Ref) != "" && !opts.Restore {
		return Result{}, fmt.Errorf("backup pull --ref requires --restore because historical snapshots replace local rows")
	}
	cfg, err := ResolveOptions(opts)
	if err != nil {
		return Result{}, err
	}
	if err := ensureRepoForRead(ctx, cfg, opts.Ref); err != nil {
		return Result{}, err
	}
	manifest, ref, err := readManifestAtRef(ctx, cfg.Repo, opts.Ref)
	if err != nil {
		return Result{}, err
	}
	var data store.SnapshotData
	if ref == "" {
		data, err = readSnapshot(cfg, manifest)
	} else {
		data, err = readSnapshotAtRef(ctx, cfg, manifest, ref)
	}
	if err != nil {
		return Result{}, err
	}
	data.NormalizeLegacyEventIDs()
	if err := data.Validate(); err != nil {
		return Result{}, err
	}
	// Opening the destination may create it or migrate an older archive.
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = st.Close() }()
	sourcePath := "backup:" + cfg.Repo
	if ref != "" {
		sourcePath += "@" + ref
	}
	mode := "merge"
	if opts.Restore {
		mode = "restore"
		err = st.RestoreSnapshot(ctx, data, sourcePath, manifest.Exported)
	} else {
		err = st.ImportSnapshot(ctx, data, sourcePath, manifest.Exported)
	}
	if err != nil {
		return Result{}, err
	}
	return Result{Repo: cfg.Repo, Changed: true, Encrypted: manifest.Encrypted, Shards: len(manifest.Shards), Messages: len(data.Messages), Ref: ref, Mode: mode}, nil
}

func Status(ctx context.Context, opts Options) (Manifest, string, error) {
	cfg, err := ResolveOptions(opts)
	if err != nil {
		return Manifest{}, "", err
	}
	if err := ensureRepoForRead(ctx, cfg, ""); err != nil {
		return Manifest{}, "", err
	}
	manifest, err := readManifest(cfg.Repo)
	if err != nil {
		return Manifest{}, "", err
	}
	return manifest, cfg.Repo, nil
}

func writeSnapshot(ctx context.Context, cfg Config, data store.SnapshotData, old Manifest) (Manifest, error) {
	shards := make([]ckbackup.Shard, 0, 10)
	if strings.TrimSpace(data.SourceIdentity) != "" {
		shards = append(shards, ckbackup.Shard{Table: "archive_metadata", Path: "data/archive_metadata.jsonl.gz.age", Rows: []archiveMetadata{{SourceIdentity: data.SourceIdentity}}})
	}
	shards = append(shards, []ckbackup.Shard{
		{Table: "contacts", Path: "data/contacts.jsonl.gz.age", Rows: data.Contacts},
		{Table: "chats", Path: "data/chats.jsonl.gz.age", Rows: data.Chats},
		{Table: "folders", Path: "data/folders.jsonl.gz.age", Rows: data.Folders},
		{Table: "folder_chats", Path: "data/folder_chats.jsonl.gz.age", Rows: data.FolderChats},
		{Table: "groups", Path: "data/groups.jsonl.gz.age", Rows: data.Groups},
		{Table: "group_participants", CountKey: "participants", Path: "data/group_participants.jsonl.gz.age", Rows: data.Participants},
		{Table: "topics", Path: "data/topics.jsonl.gz.age", Rows: data.Topics},
	}...)
	shards = append(shards, revisionShards(data.Revisions)...)
	shards = append(shards, messageShards(data.Messages)...)
	manifest, err := ckbackup.WriteSnapshot(ctx, crawlkitConfig(cfg), shards, toCrawlkitManifest(old))
	if err != nil {
		return Manifest{}, err
	}
	return fromCrawlkitManifest(manifest), nil
}

func readSnapshot(cfg Config, manifest Manifest) (store.SnapshotData, error) {
	shards, err := ckbackup.ReadSnapshot(crawlkitConfig(cfg), toCrawlkitManifest(manifest))
	if err != nil {
		return store.SnapshotData{}, err
	}
	return decodeSnapshot(shards)
}

func decodeSnapshot(shards []ckbackup.DecodedShard) (store.SnapshotData, error) {
	var data store.SnapshotData
	for _, shard := range shards {
		var err error
		switch shard.Entry.Table {
		case "archive_metadata":
			var metadata []archiveMetadata
			if err := ckbackup.DecodeJSONL(shard.Plaintext, &metadata); err != nil {
				return store.SnapshotData{}, err
			}
			if len(metadata) != 1 || strings.TrimSpace(metadata[0].SourceIdentity) == "" {
				return store.SnapshotData{}, fmt.Errorf("archive metadata must contain exactly one source identity")
			}
			data.SourceIdentity = metadata[0].SourceIdentity
		case "contacts":
			err = ckbackup.DecodeJSONL(shard.Plaintext, &data.Contacts)
		case "chats":
			err = ckbackup.DecodeJSONL(shard.Plaintext, &data.Chats)
		case "folders":
			err = ckbackup.DecodeJSONL(shard.Plaintext, &data.Folders)
		case "folder_chats":
			err = ckbackup.DecodeJSONL(shard.Plaintext, &data.FolderChats)
		case "groups":
			err = ckbackup.DecodeJSONL(shard.Plaintext, &data.Groups)
		case "group_participants":
			err = ckbackup.DecodeJSONL(shard.Plaintext, &data.Participants)
		case "topics":
			err = ckbackup.DecodeJSONL(shard.Plaintext, &data.Topics)
		case "messages":
			err = ckbackup.DecodeJSONL(shard.Plaintext, &data.Messages)
		case "message_revisions":
			err = ckbackup.DecodeJSONL(shard.Plaintext, &data.Revisions)
		default:
			return store.SnapshotData{}, fmt.Errorf("unknown backup table %q", shard.Entry.Table)
		}
		if err != nil {
			return store.SnapshotData{}, err
		}
	}
	sortMessages(data.Messages)
	sortRevisions(data.Revisions)
	return data, nil
}

func sortMessages(messages []store.Message) {
	sort.Slice(messages, func(i, j int) bool {
		if messages[i].Timestamp.Equal(messages[j].Timestamp) {
			return messages[i].SourcePK < messages[j].SourcePK
		}
		return messages[i].Timestamp.Before(messages[j].Timestamp)
	})
}

func sortRevisions(revisions []store.MessageRevision) {
	sort.Slice(revisions, func(i, j int) bool {
		if revisions[i].EventAt.Equal(revisions[j].EventAt) {
			return revisions[i].EventID < revisions[j].EventID
		}
		return revisions[i].EventAt.Before(revisions[j].EventAt)
	})
}

func revisionShards(revisions []store.MessageRevision) []ckbackup.Shard {
	return monthlyShards("message_revisions", revisions, func(r store.MessageRevision) time.Time { return r.EventAt }, sortRevisions)
}

func messageShards(messages []store.Message) []ckbackup.Shard {
	return monthlyShards("messages", messages, func(m store.Message) time.Time { return m.Timestamp }, sortMessages)
}

func monthlyShards[T any](table string, rows []T, date func(T) time.Time, order func([]T)) []ckbackup.Shard {
	buckets := map[string][]T{}
	// An empty shard keeps the zero count explicit when a table is cleared.
	if len(rows) == 0 {
		buckets["unknown/00"] = rows
	}
	for _, row := range rows {
		month := "unknown/00"
		if t := date(row).UTC(); !t.IsZero() {
			month = fmt.Sprintf("%04d/%02d", t.Year(), t.Month())
		}
		buckets[month] = append(buckets[month], row)
	}
	shards := make([]ckbackup.Shard, 0, len(buckets))
	for _, month := range slices.Sorted(maps.Keys(buckets)) {
		values := buckets[month]
		order(values)
		shards = append(shards, ckbackup.Shard{Table: table, Path: "data/" + table + "/" + month + ".jsonl.gz.age", Rows: values})
	}
	return shards
}

func readManifest(repo string) (Manifest, error) {
	manifest, err := ckbackup.ReadManifest(repo)
	if err != nil {
		return Manifest{}, err
	}
	return fromCrawlkitManifest(manifest), nil
}

func crawlkitConfig(cfg Config) ckbackup.Config {
	return ckbackup.Config{Repo: cfg.Repo, Identity: cfg.Identity, Recipients: cfg.Recipients}
}

func toCrawlkitManifest(manifest Manifest) ckbackup.Manifest {
	counts := map[string]int{
		"contacts":          manifest.Counts.Contacts,
		"chats":             manifest.Counts.Chats,
		"folders":           manifest.Counts.Folders,
		"folder_chats":      manifest.Counts.FolderChats,
		"groups":            manifest.Counts.Groups,
		"participants":      manifest.Counts.Participants,
		"topics":            manifest.Counts.Topics,
		"messages":          manifest.Counts.Messages,
		"message_revisions": manifest.Counts.Revisions,
	}
	if manifest.Counts.Metadata > 0 {
		counts["archive_metadata"] = manifest.Counts.Metadata
	}
	return ckbackup.Manifest{
		Format:     manifest.Format,
		Encrypted:  manifest.Encrypted,
		Exported:   manifest.Exported,
		Recipients: manifest.Recipients,
		Counts:     counts,
		Shards:     manifest.Shards,
		Files:      manifest.Files,
	}
}

func fromCrawlkitManifest(manifest ckbackup.Manifest) Manifest {
	participants := manifest.Counts["participants"]
	if participants == 0 {
		participants = manifest.Counts["group_participants"]
	}
	return Manifest{
		Format:     manifest.Format,
		Encrypted:  manifest.Encrypted,
		Exported:   manifest.Exported,
		Recipients: manifest.Recipients,
		Counts: Counts{
			Metadata:     manifest.Counts["archive_metadata"],
			Contacts:     manifest.Counts["contacts"],
			Chats:        manifest.Counts["chats"],
			Folders:      manifest.Counts["folders"],
			FolderChats:  manifest.Counts["folder_chats"],
			Groups:       manifest.Counts["groups"],
			Participants: participants,
			Topics:       manifest.Counts["topics"],
			Messages:     manifest.Counts["messages"],
			Revisions:    manifest.Counts["message_revisions"],
		},
		Shards: manifest.Shards,
		Files:  manifest.Files,
	}
}

func writeBackupReadme(repo string) error {
	path := filepath.Join(repo, "README.md")
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return os.WriteFile(path, []byte(backupReadme), 0o600)
}
