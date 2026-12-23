# Changelog

## Unreleased

- Text output: show control characters in names and messages as codes.

## 0.8.2 - 2026-12-22

**Highlights:** Fixed a data loss bug in `import --restore` and `backup pull --restore` that affected v0.3.5 through v0.8.1. Both commands now reject blank values before touching the archive.

- Reject blank arguments and show help before running commands. A blank chat, snapshot ref or backup override could replace the entire archive and delete local messages. Negative chat IDs still work with a space, as in `--chat -1001234567`.
- Update scripts to omit optional flags when you want the default. Passing an empty or whitespace-only value now exits with code 2. If a script expects a specific chat or snapshot, stop the script when that value is missing.

Earlier versions could also replace the archive when a backup override was blank (since v0.1.0), a chat ID was blank (since v0.2.0) or a snapshot ref was blank (since v0.3.0). Imports switched to explicit `--replace` in v0.3.4. Both commands gained `--restore` in v0.3.5.

## 0.8.1 - 2026-12-22

**Highlights:** Missing or non-directory import sources and missing or invalid backup snapshots no longer cause Telecrawl to create or migrate an archive. You can connect a local backup to its first remote and inspect an unconfigured backup without creating a Git repository.

- Check missing or non-directory import sources and validate backup snapshots before creating or migrating the destination archive. Inspecting an unconfigured backup no longer creates an empty Git repository.
- Let `backup init --remote` connect an existing local backup without replacing its Git origin. Saved settings alone never reconnect a removed origin.

### Dependencies

- Include the separate Gosec module in weekly dependency checks and update the Dockerfile frontend to 1.29.
- Wait seven days before Dependabot proposes new Go module and GitHub Actions versions.

## 0.8.0 - 2026-12-21

**Highlights:** Reimports keep cached attachments with the right message and leave newer archives untouched. Negative import limits now fail early. Go 1.27.5 includes security fixes for JSON, MIME and HTTP.

- Keep cached attachments with the correct chat and message on reimport when source keys collide.
- Reject newer archives before changing their schema or journal mode and avoid writing the version on every open.
- Reject negative `--dialogs-limit` and `--messages-limit` values before opening the source or archive. Zero still means unlimited.
- Detect native macOS accounts with `.tempkeyEncrypted.v2` and report the unsupported key format before archive writes instead of claiming no Postbox account exists. Thanks @amosgewirtz (#85).
- Speed up recent chat and forum topic lists with indexes on live rows. Existing archives build them on the next writable open.
- Use less memory when choosing recent chats and messages during a native macOS import.

### Dependencies

- Refresh Telegram, CrawlKit, network and analyzer dependencies, and use Go 1.27.5 while preserving the Go 1.27.0 language baseline and SQLite's paired libc version.
- Refresh Telegram, networking, compression and analysis dependencies while retaining Go 1.27.5 and SQLite’s required libc version.

## 0.7.0 - 2026-12-09

**Highlights:** Look up exact archived messages, observed revisions, and retained media metadata by event ID, and see why remote media candidates were excluded from downloads.

- Add read-only exact message, observed-revision, and confined media metadata lookups by opaque archive event ID, with versioned JSON errors and bounded pagination. Thanks @dougasimpson.
- Report observed age and size exclusions for remote media separately from existing download outcomes, with explicit candidate-occurrence semantics and a fixed per-import reference time. Thanks @dougasimpson.

## 0.6.1 - 2026-12-05

**Highlights:** Preserve backup commits and bracket-containing artifact deletions, and refresh dependencies with the Go 1.27.4 security update for compromised eMudhra keys.

- Preserve backup commits and bracket-containing artifact deletions with CrawlKit's literal Git path handling.
- Refresh age, Telegram, CrawlKit, SQLite and analysis dependencies; align local and CI analyzer versions while retaining Go 1.27.0 and SQLite's paired libc version.
- Refresh Telegram, CrawlKit, SQLite and analysis dependencies; build with Go 1.27.4 while retaining the Go 1.27.0 language baseline and SQLite's paired libc version.

## 0.6.0 - 2026-11-05

**Highlights:** New backups stay local until a remote is configured; saved remotes and existing origins keep working. Dependency updates remove retired OpenPGP code flagged by GO-2026-5932.

- Keep new backups local until a remote is configured, preserve saved remotes and existing origins, and report whether an upload occurred. Thanks @NasAndNora for raising the shared default-remote issue.

- Batch main CodeQL analysis weekly while preserving PR and manual scans.

### Dependencies

- Refresh SQLite, Goldmark, the release action and isolated Gosec SDK dependencies; remove the retired OpenPGP code flagged by GO-2026-5932 while retaining the Go baseline and SQLite/libc pairing.
- Refresh Brotli and network helpers plus the isolated Gosec SDK dependencies while retaining the Go baseline and SQLite compatibility pins.

## 0.5.5 - 2026-10-26

**Highlights:** SQLite lock waits honor context deadlines, with SQLite 3.54.1.

### Dependencies

- Update CrawlKit to v0.17.3 so SQLite lock waits honor context deadlines, with SQLite 3.54.1.

## 0.5.4 - 2026-10-23

**Highlights:** Preserve uncheckpointed messages during native Postbox imports by replaying committed SQLCipher WAL frames.

### Fixed

- Replay committed SQLCipher WAL frames during native Postbox imports, with consistent snapshot retries and bounded allocation, so uncheckpointed messages are preserved. (#68, #69) Thanks @parth-garg01.

### Dependencies

- Update gotd to v0.163.0, CrawlKit to v0.17.2, SQLite to v1.61.0 with libc v1.79.0, and Gosec SDK dependencies while preserving the Go 1.27.0 language baseline and Go 1.27.3 build toolchain.

## 0.5.3 - 2026-10-20

**Highlights:** Rebuild with Go 1.27.3 to fix the reachable crypto/x509 certificate-validation vulnerability.

### Security

- Build with Go 1.27.3 to fix the reachable crypto/x509 certificate-validation vulnerability GO-2026-6809 while retaining the Go 1.27.0 minimum.

## 0.5.2 - 2026-10-20

**Highlights:** Refresh decimal handling and Go tooling dependencies while preserving Go 1.27.0 source compatibility.

### Dependencies

- Refresh decimal handling and Gosec's SDK, Google API, and parser dependencies while preserving Go 1.27.0 support and SQLite's paired libc version.
- Refresh Go experimental support and Gosec tooling dependencies while retaining the Go 1.27.0 minimum and SQLite's paired libc version.
- Refresh Gosec's Anthropic, OpenAI, and Google API SDK dependencies while retaining the Go 1.27.0 minimum and Go 1.27.2 build toolchain.

## 0.5.1 - 2026-10-16

**Highlights:** Native Postbox imports preserve message fields in threaded chats, forum topic loading completes reliably, and the Gosec tooling dependency receives a gRPC security fix.

### Fixed

- Read the native Postbox `threadId` as a single Int64, so messages in chats with threads keep their author, flags, tags and type instead of being decoded from a shifted offset. Thanks @kirill-trofimov.
- Finish forum topic loading on duplicate-only pages after the advertised count is reached, while still rejecting incomplete or cycling pagination that adds topics. (#56) Thanks @kirill-trofimov.
- Clarify backup repository ownership, first-snapshot ordering, and recovery requirements for private keys and media. (#58) Thanks @dougasimpson.

### Dependencies

- Patch the Gosec tooling module's gRPC dependency for GO-2026-6443; application dependencies are unchanged.
- Build with Go 1.27.2 and refresh CrawlKit, compression, cryptography, Go support modules, and compatible analyzers while retaining the Go 1.27.0 minimum; expose a non-publishing release dry run.
- Refresh terminal color handling, decimal, OpenTelemetry, and Go support modules; align deadcode and golangci-lint pins between local checks and CI while retaining the Go 1.27.0 minimum.

## 0.5.0 - 2026-10-01

**Highlights:** Optional remote-media age and size limits keep imports manageable, while native Postbox imports scan the media cache only once.

### Fixed

- Prevent fileless media from crashing imports and apply optional remote-media age and declared-size limits to Telegram Desktop and native Postbox, including webpage attachments and progressive photos, while preserving metadata and archived media. (#48) Thanks @mbelinky.
- Scan the native Postbox media cache once per import instead of once per avatar or attachment. (#52) Thanks @SebTardif.

### Dependencies

- Update CrawlKit to v0.16.6.
- Update SQLite to v1.60.1 with libc v1.77.1, Brotli to v1.2.6, compression to v1.20.1, and strftime to v1.1.0 while preserving the Go 1.27.0 minimum.

## 0.4.1 - 2026-09-22

**Highlights:** Large native SQLCipher imports preserve SQLite's reserved locking page, and CLI filters and backup arguments are handled reliably.

### Fixed

- Preserve SQLite's all-zero reserved locking page during native SQLCipher imports while continuing to authenticate data pages. (#39, #40; thanks @n0an for the report and @goutamadwant for the fix)
- Accept search filters after the query as documented and apply `chats --unread` within folders before limiting results.
- Reject unexpected positional arguments before running flags-only commands, preventing trailing filters or backup options from being silently ignored.

## 0.4.0 - 2026-09-13

**Highlights:** Safer Telegram imports and encrypted backups preserve archive data and account boundaries; source builds now require Go 1.27, and new macOS builds require macOS 13.

### Fixed

- Abort native message extraction on malformed messages or embedded media instead of silently returning a partial import.
- Stop Telegram Desktop imports when dialog or filter queries fail.
- Require a decoded native account peer identity before archive writes instead of treating a shared lane encryption key as account identity; retain historical key-bound archives unchanged.
- Confine cached media reads to selected account/download roots and verified archived references; skip special files during bounded local probes.
- Scope encrypted-backup Git commits to literal current and previous manifest artifacts, preserve unrelated staging, and reject backup/source/identity overlaps before writes.
- Preserve an existing backup checkout's origin when configuration names a different remote, including unchanged push retries.
- Retry explicitly requested backup pushes even when unchanged, checking unpublished history first and refusing unverified paths without rewriting commits.
- Publish explicit empty message and revision shards with final backup counts so empty snapshots and retries remain unchanged, without inventing account metadata.
- Import custom dialog filters using their explicit pinned/included memberships, without passing filter IDs to the peer-folder API.
- Open archive filenames containing URI punctuation literally, preserving SQLite connection settings.
- Bound native Postbox counts and nesting before allocating decoded collections.
- Accept the exact static v0.3.7 backup README in owned files and pending history without rewriting it or accepting arbitrary README content.
- Advertise the actual JSON backup configuration path in control metadata.

### Changed

- Require Go 1.27.0 for source builds, prefer Go 1.27.1 in builds and Docker, and check the minimum toolchain and its advisories separately in CI. New macOS source builds require macOS 13 or newer.
- Require macOS 13 or newer for official macOS binaries.

### Dependencies

- Update CrawlKit to v0.16.3 and Go support modules, align SQLite v1.58.0 with its declared libc v1.75.6 dependency, and refresh pinned CI Actions and analyzers while retaining gotd v0.161.0 and the Go 1.27.0 minimum.
- Update CrawlKit to v0.15.0 for snapshot integrity and versioned encrypted backup generations, retaining gotd v0.161.0 and SQLite v1.58.0/libc v1.75.7.
- Compare canonical backup fixture paths in tests so the local gate works with macOS temporary-directory aliases.

## 0.3.7 - 2026-09-07

**Highlights:** Telegram Desktop forum imports complete reliably and reject incomplete topic pages before changing the archive.

### Fixed

- Fix Telegram Desktop forum pagination to use the correct message date and reject stalled, incomplete, or failed topic fetches before archive writes. (#35; thanks @SebTardif)

### Dependencies

- Update age to v1.3.2, SQLite to v1.58.0, CrawlKit to v0.14.7, and `golang.org/x/crypto` to v0.56.0, with compatible supporting dependency updates.
- Refresh compression, OpenTelemetry, ogen, modernc libc, and Go support modules while preserving Go 1.26.7 source compatibility.
- Build with Go 1.26.8, update the Go setup action to v7, and refresh CI analyzers, checkout patches, and the Dockerfile frontend to 1.27.

## [0.3.6] - 2026-08-31

### Fixed

- Batch and cache existing media refs during `import --fetch-media` instead of loading every media row at once, up to three times. (#31; thanks @SebTardif)
- Update the Go toolchain and Docker builder to 1.26.7 to address standard-library vulnerabilities reported by CI.

## [0.3.5] - 2026-07-26

### Added

- Preserve stable Telegram message identity and append-only revision events for baseline observations, observable message edits, and explicit deletes.

### Changed

- Move official publication to the shared signed, notarized, independently verified GitHub Actions pipeline while preserving archive names, `checksums.txt`, the stable code identifier, and Homebrew delivery.
- Require the shared publication pipeline to independently rebuild every Linux and Windows binary, compare it byte-for-byte with the staged release archive, and bind both digests into the verified inventory before publication.
- Add source-attributed tombstones to every canonical archive entity, propagate parent deletions to subordinate rows, and make account-bound backup pulls merge by default with exact replacement behind explicit `--restore`.
- Standardize maintainer Make targets while preserving the serialized, fail-closed local release gates.

### Dependencies

- Update Go dependencies, including `go-faster/errors` v0.8.0, `klauspost/compress` v1.19.1, and `go-isatty` v0.0.24.

### Fixed

- Harden release closeout against delayed GitHub asset digests, GoReleaser-added trailing note newlines, draft PATCH tag resets, and Homebrew versions that reject untapped formula files.

## [0.3.4] - 2026-07-17

### Highlights

- Ship official macOS binaries signed by the OpenClaw Foundation, notarized by Apple, and independently verified on native Apple Silicon and Intel hosts before publication.
- Preserve older archive history during routine bounded imports by merging new data by default and reserving destructive replacement for explicit `--replace` restores.
- Complete Telegram Desktop imports safely when expired or service-style document media has no document payload.
- Harden release provenance from the signed source tag through verifier-approved, identity- and digest-bound assets and the final Homebrew handoff.

### Archive safety

- Preserve chats and messages outside bounded import windows, pin and verify source identity, and keep full archive replacement behind explicit `--replace`. (#21)
- Avoid nil-pointer panics while importing Telegram Desktop document media without a document payload. (#22; thanks @sw1pp3r)

### Signed release pipeline

- Notarize every official macOS binary before GoReleaser archives it, then verify exact Foundation signing metadata, the canonical designated requirement, strict code validity, and online notarization.
- Create releases as drafts, require independent native Apple Silicon and Intel verification before publication, and require a distinct published-release verifier before Homebrew updates.
- Pin signed release tags to the repository release key and exact tag object and commit, bind every platform archive to the expected Go main package, toolchain, target, and revision, and reproducibly rebuild non-Darwin payloads.
- Source release notes from the revalidated tag, preserve the tag and notes through draft publication, and wait for verifier runs before accepting their step-bound proof.
- Bind publication and Homebrew handoff bytes to the verifier-approved release record and exact asset identities, sizes, and digests, then require tap workflow and commit provenance to match the protected source.
- Reject ambient Go build controls and executable hooks, pin verifier API reads to Telecrawl, and run native candidates only after frozen static, reproducible-build, and protected-helper proof.

### Dependencies

- Update CrawlKit to v0.14.3, gotd to v0.161.0, modernc SQLite to v1.54.0, and `golang.org/x/crypto` to v0.54.0, with all direct dependencies on their latest stable releases. (#19, #23)

## [0.3.3] - 2026-07-09

### Fixed

- Fix the documented `go install ...@latest` path: v0.3.2 module builds reported 0.3.1; tagged installs now resolve their version from Go module metadata.
- Publish and verify GitHub release notes from the matching changelog section after GoReleaser uploads the release.

## [0.3.2] - 2026-07-09

### Changed

- Update CrawlKit to the signed v0.13.4 release.
- Sign official macOS release binaries with the OpenClaw Foundation Developer ID through the managed local release keychain, while keeping CI, local development, and cross-platform snapshot builds credential-free.

### Fixed

- Build with Go 1.26.5 to fix reachable `crypto/tls` vulnerability GO-2026-5856 in official binaries.

## [0.3.1] - 2026-07-02

### Fixed

- Retry Telegram API reads after bounded, visible, and cancellable flood waits without restarting paginated imports. (#16; thanks @masonc15)

## [0.3.0] - 2026-06-19

### Added

- Archive Telegram contact records from local Postbox imports. (#7; thanks @joshp123)
- Expose Telegram contacts through the crawlkit `contact-export` metadata command for Clawdex imports. (#9; thanks @joshp123)
- Add named Git backup snapshots, history listing, and non-mutating historical restores through `backup pull --ref`.

### Changed

- Replace the Python/Telethon import bridges with native Go readers for Telegram Desktop Postbox and TData archives.
- Retry concurrent encrypted backup branch-and-tag pushes after rebasing and retargeting the unpublished tag.
- Move encrypted snapshot, Git history/tag/ref, contact export, and safe FTS query mechanics to CrawlKit while preserving the archive schema, backup manifest format, and CLI JSON contracts.

### Fixed

- Migrate older local archives before creating topic indexes and tolerate nullable optional message fields from live Telegram data.
- Fix generated backup recovery instructions to use the supported `telecrawl status` command.

## [0.2.0] - 2026-05-31

### Added

- Add `import --chat ID` for targeted single-chat imports while preserving unrelated archive data. (#1; thanks @nullyn)
- Add `metadata --json` crawlkit control metadata for schedulers and local automation.
- Docker: add a local image with packaged Python bridge dependencies, `/data` persistence, read-only `tdata` mounting docs, and Docker CI smoke coverage.
- Archive locally cached Telegram macOS Postbox media by default and add opt-in `import --fetch-media` cloud media fetching through existing local session state. (#3; thanks @joshp123)
- Archive Telegram dialog folders and forum topics, with CLI reads via
  `folders`, `chats --folder`, `topics --chat`, and `messages --topic`.
- Preserve reply/thread IDs, pinned messages, edits, forwards, reactions,
  view/reply counts, and richer media titles during import, search, and
  encrypted backup restore.

### Changed

- Update `crawlkit` to v0.7.0.

## [0.1.0] - 2026-05-08

### Added

- Initial Telegram Desktop archive CLI with `doctor`, `import`, `status`,
  `chats`, `messages`, and FTS-backed `search` commands.
- Import bridge for Telegram Desktop `tdata` using `opentele2` and Telethon,
  with `telecrawl deps install` to create the local Python environment.
- Local SQLite archive at `~/.telecrawl/telecrawl.db`, including chat/message
  counts, unread counts, media metadata, and sync state.
- Encrypted Git backups with `backup init`, `backup push`, `backup pull`, and
  `backup status`, using reusable `crawlkit` age-encrypted JSONL/Gzip shard
  helpers.
- Multi-machine backup support via age recipients, manifest verification,
  shard hash checks, and restore into a fresh archive database.
- CI and release automation for linting, tests, secret scanning, GoReleaser
  artifacts, and Homebrew tap updates.
