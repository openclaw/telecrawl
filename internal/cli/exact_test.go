package cli

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/telecrawl/internal/store"
)

func exactFixture(t *testing.T) string {
	t.Helper()
	return exactFixtureAt(t, time.Unix(100, 0).UTC())
}

func exactFixtureAt(t *testing.T, now time.Time) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "archive.db")
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	data := store.SnapshotData{SourceIdentity: "synthetic:accounts", Messages: []store.Message{
		{
			EventID: "opaque-a", SourcePK: 1, ChatJID: "account-a:100", MessageID: "cloud:7", Text: "first account", Timestamp: now,
			Tombstone: store.Tombstone{DeletedAt: now, DeletionSource: "synthetic", DeletionReason: "explicit-delete"},
		},
		{EventID: "opaque-b", SourcePK: 1, ChatJID: "account-b:100", MessageID: "cloud:7", Text: "second account", Timestamp: now},
		{EventID: "opaque-c", SourcePK: 1, ChatJID: "account-a:100", MessageID: "local:7", Text: "local namespace", Timestamp: now},
	}, Revisions: []store.MessageRevision{}}
	for _, id := range []string{"c", "a", "b"} {
		eventType := map[string]string{"a": "message_created", "b": "message_edited", "c": "message_deleted"}[id]
		data.Revisions = append(data.Revisions, store.MessageRevision{EventID: id, MessageEventID: "opaque-a", EventType: eventType, PayloadJSON: `{"text":"observed"}`, EventAt: now, ObservedAt: now, Reason: "synthetic"})
	}
	if err := st.RestoreSnapshot(t.Context(), data, "synthetic", now); err != nil {
		t.Fatal(err)
	}
	// A supported archive may have no retained observations for a message.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec("delete from message_revisions where message_event_id <> 'opaque-a'"); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExactRevisionCursorPreservesZeroTimestamp(t *testing.T) {
	path := exactFixtureAt(t, time.Unix(0, 0).UTC())
	envelope, err := exactRun(t, path, "revisions", "--event-id", "opaque-a", "--limit", "1")
	if err != nil {
		t.Fatal(err)
	}
	var first exactPage[store.MessageRevision]
	if err := json.Unmarshal(envelope["data"], &first); err != nil {
		t.Fatal(err)
	}
	envelope, err = exactRun(t, path, "revisions", "--event-id", "opaque-a", "--limit", "1", "--cursor", first.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	var second exactPage[store.MessageRevision]
	if err := json.Unmarshal(envelope["data"], &second); err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 1 || second.Items[0].EventID == first.Items[0].EventID {
		t.Fatalf("cursor repeated page: first=%#v second=%#v", first, second)
	}
}

func TestExactMessagePreservesZeroDeletionTimestamp(t *testing.T) {
	path := exactFixtureAt(t, time.Unix(0, 0).UTC())
	envelope, err := exactRun(t, path, "message", "--event-id", "opaque-a")
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Message store.Message `json:"message"`
		Deleted bool          `json:"deleted"`
	}
	if err := json.Unmarshal(envelope["data"], &data); err != nil {
		t.Fatal(err)
	}
	if !data.Deleted || !data.Message.DeletedAt.Equal(time.Unix(0, 0)) {
		t.Fatalf("lost zero-second tombstone: %#v", data)
	}
}

func TestExactMediaThroughSymlinkedArchiveParent(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	mediaDir := filepath.Join(realDir, "media")
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(mediaDir, "retained")
	if err := os.WriteFile(file, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(realDir, alias); err != nil {
		t.Fatal(err)
	}
	canonicalFile, err := filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, reference := range []string{canonicalFile, filepath.Join(alias, "media", "retained")} {
		state, path := localMediaReference(filepath.Join(alias, "media"), reference)
		if state != "available" || path != canonicalFile {
			t.Fatalf("aliased archive media: %s %q", state, path)
		}
	}
}

func exactRun(t *testing.T, path string, args ...string) (map[string]json.RawMessage, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	err := Run(t.Context(), append([]string{"--json", "--db", path}, args...), &out, &stderr)
	var envelope map[string]json.RawMessage
	if decodeErr := json.Unmarshal(out.Bytes(), &envelope); decodeErr != nil {
		t.Fatalf("invalid envelope %q: %v (command error %v)", out.String(), decodeErr, err)
	}
	if string(envelope["version"]) != "1" {
		t.Fatalf("version = %s", envelope["version"])
	}
	return envelope, err
}

func TestExactLookupNamespacesAndTombstone(t *testing.T) {
	path := exactFixture(t)
	for id, text := range map[string]string{"opaque-a": "first account", "opaque-b": "second account", "opaque-c": "local namespace"} {
		envelope, err := exactRun(t, path, "message", "--event-id", id)
		if err != nil {
			t.Fatal(err)
		}
		var data struct {
			Message store.Message `json:"message"`
			Deleted bool          `json:"deleted"`
		}
		if err := json.Unmarshal(envelope["data"], &data); err != nil {
			t.Fatal(err)
		}
		if data.Message.Text != text || data.Message.EventID != id || data.Deleted != (id == "opaque-a") {
			t.Fatalf("lookup %s = %#v", id, data)
		}
	}
}

func TestExactRevisionsPaginationAndEmptyLists(t *testing.T) {
	path := exactFixture(t)
	var ids []string
	cursor := ""
	for range 3 {
		args := []string{"revisions", "--event-id", "opaque-a", "--limit", "1"}
		if cursor != "" {
			args = append(args, "--cursor", cursor)
		}
		envelope, err := exactRun(t, path, args...)
		if err != nil {
			t.Fatal(err)
		}
		var page exactPage[store.MessageRevision]
		if err := json.Unmarshal(envelope["data"], &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Truncated != (page.NextCursor != "") {
			t.Fatalf("page = %#v", page)
		}
		ids = append(ids, page.Items[0].EventID)
		cursor = page.NextCursor
	}
	if !reflect.DeepEqual(ids, []string{"a", "b", "c"}) || cursor != "" {
		t.Fatalf("pagination = %v, cursor %q", ids, cursor)
	}
	for _, command := range []string{"revisions", "media"} {
		envelope, err := exactRun(t, path, command, "--event-id", "opaque-b")
		if err != nil || !bytes.Contains(envelope["data"], []byte(`"items": []`)) {
			t.Fatalf("empty %s: %s, %v", command, envelope["data"], err)
		}
	}
}

func TestExactArgumentDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"message", "extra"}, "message takes flags only"},
		{[]string{"message", "--event-id"}, "flag needs an argument: -event-id"},
		{[]string{"message", "--event-id", " "}, "--event-id is required; --limit must be between 1 and 100"},
		{[]string{"message", "--message-id", "7"}, "flag provided but not defined: -message-id"},
	} {
		envelope, err := exactRun(t, filepath.Join(t.TempDir(), "absent"), tc.args...)
		if ExitCode(err) != 2 || !bytes.Contains(envelope["error"], []byte(tc.want)) {
			t.Errorf("%v: %s, %v", tc.args, envelope["error"], err)
		}
	}
}

func TestExactErrorsBeforeEffects(t *testing.T) {
	for _, args := range [][]string{
		{"message"},
		{"revisions", "--event-id", "id", "--cursor="},
		{"message", "--message-id", "7"},
		{"message", "--event-id", "id", "extra"},
		{"revisions", "--event-id", "id", "--limit", "101"},
		{"revisions", "--event-id", "id", "--limit", "0"},
		{"revisions", "--event-id", "id", "--cursor", "invalid"},
	} {
		root := t.TempDir()
		envelope, err := exactRun(t, filepath.Join(root, "absent", "db"), args...)
		if ExitCode(err) != 2 || !bytes.Contains(envelope["error"], []byte(`"invalid_argument"`)) {
			t.Fatalf("%v: %s, %v", args, envelope["error"], err)
		}
		entries, _ := os.ReadDir(root)
		if len(entries) != 0 {
			t.Fatal("invalid invocation wrote files")
		}
	}
	path := exactFixture(t)
	envelope, err := exactRun(t, path, "message", "--event-id", "absent")
	if ExitCode(err) != 1 || !bytes.Contains(envelope["error"], []byte(`"message_not_found"`)) {
		t.Fatalf("missing message: %s, %v", envelope["error"], err)
	}
}

func TestExactMediaConfinement(t *testing.T) {
	root := filepath.Join(t.TempDir(), "media")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "retained")
	if err := os.WriteFile(file, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("not to be read"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ path, state string }{
		{file, "available"},
		{"retained", "available"},
		{"", "not_retained"},
		{filepath.Join(root, "absent"), "missing"},
		{outside, "rejected"},
		{link, "rejected"},
		{"../outside", "rejected"},
	} {
		state, path := localMediaReference(root, tt.path)
		if state != tt.state || (state != "available" && path != "") {
			t.Fatalf("%q: %s %q, want %s", tt.path, state, path, tt.state)
		}
	}
	if state, path := localMediaReference(root, outside, filepath.Dir(outside)); state != "rejected" || path != "" {
		t.Fatalf("unrelated alias escaped confinement: %s %q", state, path)
	}
}

func TestExactMediaResolvesImporterRelativePaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "media")
	digest := strings.Repeat("a", 64)
	if err := os.MkdirAll(filepath.Join(root, "aa"), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "aa", digest)
	if err := os.WriteFile(file, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, reference := range []string{filepath.Join("media", "aa", digest), filepath.Join("nested", "media", "aa", digest), filepath.Join("..", "nested", "media", "aa", digest)} {
		state, path := localMediaReference(root, reference)
		if state != "available" || !strings.HasSuffix(path, filepath.Join("media", "aa", digest)) {
			t.Fatalf("relative imported media %q: %s %q", reference, state, path)
		}
	}
}

func TestExactMediaOutputDoesNotEchoOutsidePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.db")
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "private")
	data := store.SnapshotData{Messages: []store.Message{{EventID: "media-event", SourcePK: 1, ChatJID: "100", MessageID: "7", MediaPath: outside, MediaType: "photo", MediaSize: 123, Timestamp: time.Unix(100, 0)}}}
	if err := st.RestoreSnapshot(t.Context(), data, "synthetic", time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	for _, command := range []string{"message", "media"} {
		envelope, err := exactRun(t, path, command, "--event-id", "media-event")
		if err != nil || strings.Contains(string(envelope["data"]), outside) {
			t.Fatalf("%s exposed raw path: %s, %v", command, envelope["data"], err)
		}
		if command == "media" && !bytes.Contains(envelope["data"], []byte(`"rejected"`)) {
			t.Fatalf("media missing rejected state: %s", envelope["data"])
		}
	}
}

func TestExactMediaResolvesDatabaseFileSymlink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.db")
	mediaDir := filepath.Join(filepath.Dir(path), "media")
	if err := os.Mkdir(mediaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	mediaPath := filepath.Join(mediaDir, "retained")
	if err := os.WriteFile(mediaPath, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	mediaPath, err := filepath.EvalSymlinks(mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	data := store.SnapshotData{Messages: []store.Message{{EventID: "file-link", SourcePK: 1, ChatJID: "100", MessageID: "7", MediaPath: mediaPath, MediaType: "photo", Timestamp: time.Unix(100, 0)}}}
	if err := st.RestoreSnapshot(t.Context(), data, "synthetic", time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	alias := filepath.Join(t.TempDir(), "linked.db")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	envelope, err := exactRun(t, alias, "media", "--event-id", "file-link")
	if err != nil || !bytes.Contains(envelope["data"], []byte(`"local_state": "available"`)) {
		t.Fatalf("database symlink media: %s, %v", envelope["data"], err)
	}
}

func TestExactMediaPreservesSelectedParentAlias(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "moved")
	old := filepath.Join(root, "old")
	if err := os.MkdirAll(filepath.Join(target, "media"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, old); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "media", "retained"), []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), filepath.Join(target, "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	data := store.SnapshotData{Messages: []store.Message{{EventID: "moved", SourcePK: 1, ChatJID: "100", MessageID: "7", MediaPath: filepath.Join(old, "media", "retained"), MediaType: "photo", Timestamp: time.Unix(100, 0)}}}
	if err := st.RestoreSnapshot(t.Context(), data, "synthetic", time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	envelope, err := exactRun(t, filepath.Join(old, "archive.db"), "media", "--event-id", "moved")
	if err != nil || !bytes.Contains(envelope["data"], []byte(`"local_state": "available"`)) {
		t.Fatalf("moved archive alias: %s, %v", envelope["data"], err)
	}
}
