# telecrawl

![telecrawl banner](docs/assets/readme-banner.jpg)

Telecrawl stores Telegram messages in a searchable SQLite archive at
`~/.telecrawl/telecrawl.db`. Search and archive reads work offline.

- Telegram Desktop imports use the first account in `tdata` to fetch dialogs
  and messages from Telegram, even without `--fetch-media`.
- Native macOS imports read local Postbox databases and cached files.
  `--fetch-media` also requests missing media from Telegram.
- `backup init` and `backup push` write age-encrypted shards to Git and upload
  only with a configured remote. Use `--no-push` to keep changes local.
  Message text, chat and sender names, contact details, avatar paths and media
  metadata stay inside the encrypted payloads.

## Install

```bash
brew tap openclaw/tap
brew install telecrawl
```

Official Homebrew macOS binaries require macOS 13 or newer as of Telecrawl 0.4.0.
They are signed with the OpenClaw Foundation Developer ID and notarized by Apple
before publication. Source builds and cross-platform snapshots remain
credential-free.

Or install with Go:

```bash
go install github.com/openclaw/telecrawl/cmd/telecrawl@latest
```

Supported source builds require Go 1.27.3 or newer (macOS 13 or newer on macOS).
The module retains the Go 1.27.0 language baseline. CI, Docker, and vulnerability
checks use the patched Go 1.27.5 compiler so dependency downloads reject the
compromised eMudhra keys.
Gosec uses the separate `tools` module to pin a Go 1.27-compatible parser
without adding analyzer dependencies to the application module. `make lint`
and CI both run it from the repository root.
This source-build requirement does not change the support claims of older
released binaries.

Maintainer release gates are documented in [docs/releasing.md](docs/releasing.md).

### Docker

```bash
docker build -t telecrawl .
docker run --rm -v "$HOME/.telecrawl:/data" -v "$HOME/Library/Application Support/Telegram Desktop/tdata:/tdata:ro" telecrawl --source /tdata doctor
docker run --rm -v "$HOME/.telecrawl:/data" -v "$HOME/Library/Application Support/Telegram Desktop/tdata:/tdata:ro" telecrawl --source /tdata import
```

Mount Telegram Desktop `tdata` read-only and keep the archive/config under `/data`.

## Arguments and help

Put global options such as `--db`, `--source` and `--json` before the command.
Omit optional flags to use defaults. Missing, empty and whitespace-only option
values and search queries exit 2 before Telecrawl opens files. In particular,
omit `--chat` for a full restore and omit `--ref` for the current snapshot.

Use `telecrawl help backup pull` or `telecrawl backup pull --help` for command
help. Anywhere before `--`, `--help` or `-h` prints help and exits without
running the command, even in place of an option value.

Negative group and channel IDs work with either `telecrawl messages --chat -1001234567`
or `telecrawl messages --chat=-1001234567`. A negative integer or decimal can
stand alone unless it matches a registered flag. Each option still enforces its
own type and range. For other values starting with a dash, use `--option=-value`.

## Import

```bash
telecrawl doctor
telecrawl import
telecrawl status
```

By default an import merges the latest 200 dialogs and up to 500 messages per
dialog into the archive. Chats and messages outside that window remain stored.

Both limits must be non-negative. Use `0` to remove a limit. If the source
path is missing or is not a directory, the import stops before creating or
migrating the archive.

```bash
telecrawl import --dialogs-limit 0 --messages-limit 0
```

For a destructive full restore, explicitly replace the archive with the import:

```bash
telecrawl import --dialogs-limit 0 --messages-limit 0 --restore
```

`--restore` deletes all existing archive rows before storing the fetched import.
It cannot be combined with `--chat`. Default merges require the same Telegram
account identity as the existing archive, even when the source path is unchanged;
use `--restore` when intentionally switching the archive to a different source.
On the first import after upgrading an archive with legacy source metadata, use
`--adopt-source` once to assert that the current Telegram account belongs to
this archive without deleting rows. Message overlap is not treated as account
proof because different accounts can share the same group or channel history.
`--adopt-source` cannot override a different already-canonical source and cannot
be combined with `--restore`.

Large native Postbox databases may contain an all-zero SQLite reserved locking
page at the 1 GiB boundary. Imports preserve that reserved page and continue to
authenticate every data page; other zero pages or invalid HMACs abort the import.
Native imports include committed transactions still in `db_sqlite-wal`, even
before Telegram checkpoints them into the main database. If Telegram keeps
changing the database during snapshot capture, the import stops before archive
writes; quit Telegram and retry. Incomplete WAL transactions are ignored, and
committed pages must pass SQLCipher authentication.

Native decryption still loads the database and its WAL into memory, so large
sources require substantial available RAM.

Native accounts whose lane contains only `.tempkeyEncrypted.v2` are detected,
but that key format is not yet supported. `doctor` identifies the format and
`import` stops with an explicit unsupported-format error before changing the
archive. Keep the original key and database files unchanged; renaming the v2 key
does not convert it to the legacy format.

Maintainers can reproduce the locking-page import with a generated synthetic
database (more than 1 GiB of disk and several GiB of RAM):

```bash
make build
TELECRAWL_LOCKING_PROOF_BINARY="$PWD/bin/telecrawl" go test -count=1 -timeout=10m -v ./internal/telegramdesktop -run '^TestSQLCipherLockingPageCLI$'
```

Native Postbox imports require a decodable authorized account peer ID. A shared
lane encryption key is not account identity; missing or malformed account state
now stops the import before archive writes. Existing archives bound by older
versions to a key-derived identity are retained unchanged and cannot be
automatically attributed or rebound. Keep those archives and their media; use a
separate archive for verified imports until you have chosen an explicit operator
migration or reimport procedure. `--adopt-source` does not override that binding.

Canonical chats, folders and memberships, topics, contacts, groups and
participants, and messages retain explicit Telegram tombstones with deletion
time, source, and reason. Missing rows in a bounded import are not deletions.
Message identities remain stable across imports, and observable Telegram edits
and explicit deletes are retained as append-only revision events. Upgrading an
older archive seeds a baseline observation for every existing message before a
later edit can replace its canonical payload. Telecrawl checks for a newer schema
before changing the journal mode or creating tables. Reopening a current archive
does not rewrite the schema version.

When reusing a cached attachment, Telecrawl matches the source key, chat and
message ID together. A matching source key alone can refer to another message.

Add `--fetch-media` when you also want Telegram cloud media that is not cached
locally:

```bash
telecrawl import --dialogs-limit 0 --messages-limit 0 --fetch-media
```

Limit cloud downloads by message age and declared file size:

```bash
telecrawl import --fetch-media --fetch-media-max-age 168h --fetch-media-max-mb 20
```

These optional limits apply to both Telegram Desktop and native Postbox imports,
including webpage attachments. Age uses Go duration syntax (for example `168h`
for seven days); size is in MiB (1,048,576 bytes). Both default to `0` for no
limit and reject negative values. The size limit uses Telegram's declared size;
attachments with unknown sizes remain eligible. Old Postbox messages are skipped
before remote lookup. Skipped messages keep their metadata, and the limits do
not remove existing archived media or prevent local cached-media imports.

Remote media fetches are bounded best-effort operations. Import stats report how
many remote media candidates were attempted, downloaded, still missing,
unavailable, timed out, or errored.

Import JSON also includes `media_policy_reporting` with `version: 1`,
`counting_unit: "remote_media_candidate_occurrence"`, `enabled`, and
`remote_media_excluded_age` / `remote_media_excluded_size` (including zero).
These count observed exclusions, not unique files: two messages referencing
the same uncached resource can count twice. Age is checked first against one
reference time per import; a candidate exceeding both limits counts only as
an age exclusion. Equality and unknown declared sizes remain eligible.
Retained or cached binaries are excluded from these counts.

The backends assess different populations. Postbox can reject broad local media
candidates by age before confirming that they have downloadable attachments;
size exclusions require a declared size obtained during the normal lookup.
No extra requests are made for reporting. Missing authorization is not a policy
exclusion. `enabled` means cloud fetching was requested, not that every candidate
was assessed; zero counts do not prove complete assessment. Without `--fetch-media`,
`enabled` is false and both counts are zero. Existing outcome counters retain
their meanings and cannot be combined arithmetically with policy counts.

Repeat imports reuse existing archived media for the same source before remote
fetch is attempted, so `--fetch-media` only tries media that is not already in
the local archive.

Native Postbox can tag link previews, polls, geo/live-geo, service messages, or
deleted messages as broad media candidates. `telecrawl` archives their decoded
message metadata separately from binary media, and only keeps them as media rows
when Telegram returns a downloadable file.
`metadata_json` is a local source-native Postbox payload for later rendering or
search; it is not a cross-source schema and can contain private Telegram
metadata.

When no `--source` is provided on macOS, `telecrawl` checks Telegram Desktop
`tdata` first, then the native Telegram for macOS group container. No backend
flag is needed. To import a copied archive directly:

```bash
telecrawl import --path "$HOME/Library/Group Containers/6N38VWS5BX.ru.keepcoder.Telegram"
```

Native macOS imports include every local `account-*` database they find; if more
than one account is present, stored chat and sender IDs are account-scoped to
avoid collisions. Each import indexes each account’s media cache once, archives
cached media by default, and stores Telegram peer records as contacts for message
enrichment. Contacts can include phone numbers,
usernames, and archived avatar paths when those values exist locally, and are
visible through `telecrawl contacts`. `--fetch-media` also uses the existing
native Telegram session to fetch missing cloud media when account auth data is
present; this does not launch Telegram or start a login/2FA flow.

Native Postbox messages with a thread ID preserve their author, flags, tags, and
text. Reimport affected chats to refresh messages decoded by older versions.

Useful reads:

```bash
telecrawl folders
telecrawl contacts
telecrawl chats --limit 20
telecrawl chats --folder FOLDER_ID
telecrawl chats --folder FOLDER_ID --unread --limit 20
telecrawl chats --unread
telecrawl topics --chat CHAT_ID
telecrawl messages --limit 20
telecrawl messages --chat CHAT_ID --after 2026-01-01
telecrawl messages --chat CHAT_ID --topic TOPIC_ID
telecrawl messages --chat CHAT_ID --pinned
telecrawl search "query"
telecrawl search "query" --chat CHAT_ID --topic TOPIC_ID
```

Search filters can follow the query as shown above, or precede it. Negative
numbers work in either position. For other queries beginning with a hyphen,
put the filters first and use `--` before the query, as in
`telecrawl search --chat CHAT_ID -- "--help"`. Folder and unread filters combine;
the limit applies to matching unread chats within that folder.

Archive, import, and backup commands reject unexpected positional arguments
before opening the archive or changing backup state. Use named flags for paths
and filters; only `search` accepts a positional query.

### Exact archived records

Use an `event_id` returned by `messages` or `search` to read one exact stored
message, including a deleted message, its observed revisions, or its retained
attachment metadata:

```bash
telecrawl --db /path/to/archive.db --json message --event-id EVENT_ID
telecrawl --db /path/to/archive.db --json revisions --event-id EVENT_ID --limit 20
telecrawl --db /path/to/archive.db --json media --event-id EVENT_ID --limit 20
```

Event IDs are opaque and scoped to the selected archive. Copy them unchanged;
do not construct them from Telegram message numbers. The message output retains
`event_id`, `source_pk`, `chat_jid`, and `message_id`, preserving stored account
and cloud/local namespace distinctions. There is no numeric-ID shorthand.

These three commands open only existing schema-version-5 archives, without
creating directories, migrating schemas, importing, opening Telegram sessions,
making network calls, or downloading media. Recognizable older archives need an
explicit import to migrate; unrelated, newer or incomplete schemas are rejected. Reads observe
committed WAL data without using SQLite immutable mode. SQLite may use its
normal WAL shared-memory/locking facilities; these commands do not change
archive rows, schema, database bytes, or WAL records.
Empty database files and existing shared-memory sidecars that are linked or
special files are rejected before SQLite opens the archive.
Relative database paths resolve from the physical working directory. On Windows,
paths specifying a drive or root must be fully qualified.
Missing or incompatible exact-message/revision indexes are unsupported; readers
never create them or fall back to unbounded table scans.

JSON output uses a versioned envelope: `{"version":1,"ok":true,"data":...}`,
or `{"version":1,"ok":false,"error":{"code":"...","message":"..."}}`.
Message data contains `message` and an explicit `deleted` boolean; observed
deletion time, source, and reason remain on `message`. Raw media paths are omitted
there; use `media` for confined local references. Revision and media data contain
`event_id`, `items` (an array, including when empty), `truncated`, and, only when
truncated, `next_cursor`. Default limit is 20; allowed limits are 1–100.

Revisions are ordered oldest first by event time, then revision event ID. Pass
`--cursor NEXT_CURSOR` back to `revisions` with the same archive and message ID
to continue. Treat cursors as opaque; do not reuse them for other commands or
archives. Each invocation reads one consistent snapshot, but pagination across
invocations is not a frozen snapshot: newly imported, backdated observations
may require restarting the listing. The current schema retains at most one
canonical media attachment per message, so media pages never truncate.

Revision `payload_json` is the retained source observation, not a new normalized
schema. Revisions and tombstones describe observed edits/deletions only; an empty
history or `deleted:false` does not establish complete Telegram history. A
chat-wide tombstone listing is not part of this interface.

Media items report retained type, title, URL and size when present. No hash is
invented or computed during lookup. Local paths must be regular files below the
resolved archive file's sibling `media/` directory; database file/parent aliases
resolve to that same root, while traversal, media symlinks and special
files are rejected. `local_state` is `available`, `missing`, `not_retained`,
`rejected`, or `unavailable` (a filesystem access error); only `available`
includes `local_path`. The command reads filesystem metadata, not attachment
contents. Availability is an observation, not a promise that a later file open
will succeed. Backups retain metadata but not binaries, so `missing` is normal
after restoring an archive without its media directory.

Relative references using the importer's content-addressed layout
`.../media/PREFIX/SHA256` are rebased under the selected archive's media root;
other relative references are interpreted from that root. Neither form can
escape it, and lookup does not verify or report a hash inferred from a filename.

Errors use `archive_not_found`, `schema_unsupported`, `migration_required`,
`message_not_found`, `invalid_argument`, `ambiguous_identity` (a damaged archive
with duplicate event IDs), or `archive_read_failed`. Errors exit 1, except
invalid arguments exit 2; successful empty revision/media lists exit 0.

Telegram folders, forum topics, reply/thread IDs, pinned messages, edits,
forwards, reactions, view/reply counts, and richer media titles are archived
when the local source or Telegram API exposes them for the active account.
Telegram Desktop forum pagination uses the last-message date (or creation date
when Telegram explicitly selects that order). A page containing only previously
collected topics finishes paging once a positive advertised count is satisfied.
Counts alone do not stop pages that still make progress. Incomplete, stalled, or failed
topic fetches abort the import before archive rows are merged or replaced;
reaching the 1,000-page safety bound also returns an error.

Folder rows include explicit membership from Telegram dialog filters; dynamic
folder rules are recorded as metadata and may not expand to every matching
chat.

Add `--json` before the command for machine-readable output:

```bash
telecrawl --json status
telecrawl --json search "invoice"
```

Text output shows control characters in names and messages as codes such as
`\u001b`. Both formats decode to the original values.

## Data Paths

Defaults:

- Telegram Desktop source: `~/Library/Application Support/Telegram Desktop/tdata`
- native macOS Postbox source:
  `~/Library/Group Containers/6N38VWS5BX.ru.keepcoder.Telegram`
- archive DB: `~/.telecrawl/telecrawl.db`
- archived media copied from local Telegram caches, plus Telegram cloud media
  when `--fetch-media` is used: `~/.telecrawl/media/`
- backup config: `~/.telecrawl/backup.json`
- age identity: `~/.telecrawl/age.key`
- backup checkout: `~/Projects/backup-telecrawl`

Override the archive DB:

```bash
telecrawl --db /tmp/telecrawl.db status
```

Override the Telegram source:

```bash
telecrawl --source "/path/to/tdata" doctor
telecrawl --source "/path/to/tdata" import
telecrawl --source "/path/to/6N38VWS5BX.ru.keepcoder.Telegram" import
```

## Backup

Create a private backup repository under your own GitHub account first. Replace
`YOUR_USER` below with that account; the repository must exist and your Git
credentials must have write access. Initialize without pushing, inspect the
repo and remote printed by init, then explicitly upload the encrypted snapshot:

```bash
telecrawl backup init \
  --repo ~/Projects/backup-telecrawl \
  --remote https://github.com/YOUR_USER/backup-telecrawl.git \
  --no-push
# Check the repo and remote printed by init before uploading.
telecrawl backup push
telecrawl backup status
```

There is no default remote. Without `--remote`, a saved `remote`, or an existing
Git `origin`, `backup init` and `backup push` commit locally without uploading.
Their output reports `pushed: false` when no upload occurs. `--no-push` also
keeps changes local when a remote exists. Existing saved remotes and Git origins
keep working and are not silently rewritten; an existing origin takes precedence.

Initialize a local-only backup without GitHub access:

```bash
telecrawl backup init
telecrawl backup push
```

To connect that local backup to an empty private repository later, add its
first Git origin explicitly. Relative local paths start in the directory where
you run the command. Check the destination before uploading.

```bash
telecrawl backup init --remote https://github.com/YOUR_USER/backup-telecrawl.git --no-push
git -C ~/Projects/backup-telecrawl remote -v
telecrawl backup push
```

An existing origin keeps its URL. Removing it with Git disconnects the checkout.
A saved URL alone will not reconnect it.

Use a different repository or config path:

```bash
telecrawl backup init \
  --config ~/.telecrawl/backup.json \
  --repo ~/Projects/backup-telecrawl \
  --remote https://github.com/YOUR_USER/backup-telecrawl.git \
  --no-push
```

Inspect backup metadata:

```bash
telecrawl backup status
telecrawl backup snapshots
```

Merge the latest backup into the current archive DB:

```bash
telecrawl backup pull
telecrawl status
```

Without a checkout or remote, backup reads leave the directory alone. A copied
snapshot with a manifest and shards but no `.git` is read locally, even with a
saved remote. Pulls read and validate the snapshot before opening the
destination archive.

Default pulls preserve destination-only rows and tombstones. Current backups
carry the Telegram account identity inside an encrypted metadata shard, and a
merge is rejected when that identity differs from the destination. Legacy
backups without this identity can merge only into an empty archive; use explicit
restore mode when the local archive must exactly match such a snapshot:

```bash
telecrawl backup pull --restore
```

Every changed backup is a Git commit. Add a non-moving, visible checkpoint tag
when needed, then restore that tag, commit, or branch without switching the
backup checkout:

```bash
telecrawl backup push --tag snapshot/before-migration
telecrawl --db /tmp/telecrawl-history.db backup pull --restore --ref snapshot/before-migration
```

`backup snapshots --limit N` lists recent manifest-changing commits and tags.
Keep tag names non-sensitive because Git metadata is not encrypted.

Restore into a throwaway DB for validation:

```bash
telecrawl --db /tmp/telecrawl-restore-test.db backup pull --restore
telecrawl --db /tmp/telecrawl-restore-test.db status
```

## Backup Security Model

Backup shards are JSONL, gzip-compressed with deterministic gzip metadata, and
encrypted with age before Git sees them.

Git can still see cleartext metadata:

- export time
- public age recipients
- table names
- row counts
- shard paths
- encrypted byte sizes
- plaintext shard hashes
- backup cadence and which encrypted shards changed

Git cannot read message text, chat names, sender names, contact phone numbers,
contact usernames, avatar path metadata, or media metadata without an age
identity. Binary media files and cached avatar files archived in
`~/.telecrawl/media/` are local only and are not included in backup shards.

Keep `~/.telecrawl/age.key` private. If you lose it and no other recipient can
decrypt the backup, the encrypted backup cannot be restored.

### Recovery checklist

- Keep a protected recovery copy of the age identity separately from the Git
  backup, for example in a password manager or separately encrypted backup.
  Do not commit the private identity to the backup repository.
- Back up `~/.telecrawl/media/` separately if downloaded attachments or cached
  avatars must survive loss of this machine. The encrypted Git shards retain
  their metadata, not those binary files.
- Retain the repository URL, backup configuration and a known-good snapshot
  reference so the archive can be reconstructed on another machine.
- Validate a restore into a throwaway database using the commands above before
  replacing the working archive. Recover binary media separately and check
  that restored attachments remain accessible.

Git snapshots preserve the archive, not the original Telegram session. A new
machine may need fresh Telegram authorization to resume imports; session
credentials should not be added to the Git backup.

## Multi-Machine Backups

On another machine:

```bash
telecrawl backup init --no-push
cat ~/.telecrawl/backup.json
```

Copy that machine's public `recipient` into the first machine's
`~/.telecrawl/backup.json`, then re-encrypt current shards:

```bash
telecrawl backup push
```

The private `AGE-SECRET-KEY-...` identity must not be committed or shared.

## Start a separate archive

Use a fresh directory so the new database also has its own media directory.

```bash
archive_dir="$(mktemp -d "$HOME/.telecrawl-new.XXXXXXXX")" &&
  telecrawl --db "$archive_dir/telecrawl.db" status
```

Use the same `--db` path when importing and searching the new archive.
Keep the original directory intact until you have verified the new archive and
its backups. Deleting `~/.telecrawl` also removes the default backup identity
`age.key`. Losing the only working identity makes encrypted backups unreadable.
