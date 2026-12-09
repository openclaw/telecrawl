package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNullableDeletionTimePreservesEpoch(t *testing.T) {
	if !fromNullUnix(sql.NullInt64{}).IsZero() {
		t.Fatal("NULL deletion time should be absent")
	}
	if got := fromNullUnix(sql.NullInt64{Valid: true}); !got.Equal(time.Unix(0, 0)) {
		t.Fatalf("explicit epoch deletion became %v", got)
	}
}

func TestReadOnlyPreservesOperationalFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.db")
	_ = openTestStore(t, path)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := OpenReadOnly(ctx, path)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("operational error became schema error: %v", err)
	}
}

func TestReadOnlyRejectsMissingOrIncompatibleReadIndexes(t *testing.T) {
	for _, change := range []string{
		"drop index idx_message_revisions_message",
		"drop index idx_message_revisions_message; create index idx_message_revisions_message on message_revisions(event_at,message_event_id,event_id)",
	} {
		path := filepath.Join(t.TempDir(), "archive.db")
		writer := openTestStore(t, path)
		if _, err := writer.db.Exec(change); err != nil {
			t.Fatal(err)
		}
		reader, err := OpenReadOnly(t.Context(), path)
		if reader != nil {
			_ = reader.Close()
			t.Fatal("accepted archive without its bounded-read index")
		}
		var readErr *ReadError
		if !errors.As(err, &readErr) || readErr.Code != "schema_unsupported" {
			t.Fatalf("index error = %v", err)
		}
	}
}

func TestExactRecordUsesBinaryOpaqueIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	schema := strings.Replace(schemaSQL, "event_id text not null unique", "event_id text collate nocase not null unique", 1)
	indexes := strings.Replace(indexSQL, "messages(event_id)", "messages(event_id collate BINARY)", 1)
	if _, err := db.Exec(schema + indexes + `pragma user_version=5;
insert into messages(event_id,source_pk,chat_jid,msg_id,ts,from_me) values('abc',1,'100','1',1,0);`); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	_, _, err = reader.ExactRecord(t.Context(), "ABC", 0, 0, "")
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Code != "message_not_found" {
		t.Fatalf("opaque ID matched a different case: %v", err)
	}
}

func TestRevisionCursorSeeksBothIndexKeys(t *testing.T) {
	st := openTestStore(t, filepath.Join(t.TempDir(), "archive.db"))
	rows, err := st.db.QueryContext(t.Context(), "explain query plan "+revisionSQL+revisionCursorPredicate+" order by event_at,event_id COLLATE BINARY limit ?", "message", 1, "cursor", 20)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var plan string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "(event_at,event_id)>(?,?)") {
		t.Fatalf("cursor does not seek both ordering keys: %s", plan)
	}
}

func TestReadOnlyResolvesSymlinkBeforeParentTraversal(t *testing.T) {
	base := t.TempDir()
	target := t.TempDir()
	if err := os.Mkdir(filepath.Join(target, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{filepath.Join(base, "archive.db"): "wrong", filepath.Join(target, "archive.db"): "selected"} {
		st := openTestStore(t, path)
		if _, err := st.db.Exec(`insert into messages(event_id,source_pk,chat_jid,msg_id,ts,from_me,text) values('event',1,'100','1',1,0,?)`, text); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(filepath.Join(target, "child"), alias); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(t.Context(), alias+string(filepath.Separator)+".."+string(filepath.Separator)+"archive.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	message, _, err := reader.ExactRecord(t.Context(), "event", 0, 0, "")
	if err != nil || message.Text != "selected" {
		t.Fatalf("opened wrong archive: %#v, %v", message, err)
	}
}

func TestReadOnlyResolvesPhysicalWorkingDirectory(t *testing.T) {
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
	if err := os.Symlink(child, alias); err != nil {
		t.Fatal(err)
	}
	t.Chdir(alias)
	t.Setenv("PWD", alias)
	reader, err := OpenReadOnly(t.Context(), "../archive.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	message, _, err := reader.ExactRecord(t.Context(), "event", 0, 0, "")
	if err != nil || message.Text != "selected" {
		t.Fatalf("logical PWD selected wrong archive: %#v, %v", message, err)
	}
}

func TestReadOnlyResolvesSymlinkWhenLogicalArchiveIsAbsent(t *testing.T) {
	base := t.TempDir()
	target := t.TempDir()
	if err := os.Mkdir(filepath.Join(target, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = openTestStore(t, filepath.Join(target, "archive.db"))
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(filepath.Join(target, "child"), alias); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(t.Context(), alias+string(filepath.Separator)+".."+string(filepath.Separator)+"archive.db")
	if err != nil {
		t.Fatal(err)
	}
	_ = reader.Close()
}

func TestReadOnlySchemaAndNoCreation(t *testing.T) {
	for _, tt := range []struct {
		name, setup, code string
	}{
		{"missing", "", "archive_not_found"},
		{"old", schemaSQL + "pragma user_version=4", "migration_required"},
		{"foreign", "create table unrelated(value text); pragma user_version=4", "schema_unsupported"},
		{"empty", "pragma user_version=0", "schema_unsupported"},
		{"future", "pragma user_version=6", "schema_unsupported"},
		{"missing_tables", "pragma user_version=5", "schema_unsupported"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "archive.db")
			var before []byte
			if tt.setup != "" {
				db, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(tt.setup); err != nil {
					t.Fatal(err)
				}
				_ = db.Close()
				before, _ = os.ReadFile(path)
			}
			st, err := OpenReadOnly(t.Context(), path)
			if st != nil {
				_ = st.Close()
				t.Fatal("opened incompatible archive")
			}
			var readErr *ReadError
			if !errors.As(err, &readErr) || readErr.Code != tt.code {
				t.Fatalf("error = %v, want %s", err, tt.code)
			}
			after, err := os.ReadFile(path)
			if tt.setup == "" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatal("missing archive was created")
				}
			} else if !bytes.Equal(before, after) {
				t.Fatal("incompatible archive was modified")
			}
		})
	}
}

func TestReadOnlySeesCommittedWALWithoutWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.db")
	writer := openTestStore(t, path)
	if _, err := writer.db.Exec(`pragma wal_autocheckpoint=0;
insert into messages(event_id,source_pk,chat_jid,msg_id,ts,from_me,text) values('wal-event',1,'account:100','cloud:1',1,0,'committed in WAL')`); err != nil {
		t.Fatal(err)
	}
	beforeDB, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeWAL, err := os.ReadFile(path + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	message, _, err := reader.ExactRecord(t.Context(), "wal-event", 0, 0, "")
	if err != nil || message.Text != "committed in WAL" {
		t.Fatalf("WAL read: %#v, %v", message, err)
	}
	if _, err := reader.db.Exec("delete from messages"); err == nil {
		t.Fatal("reader allowed a write")
	}
	_ = reader.Close()
	afterDB, _ := os.ReadFile(path)
	afterWAL, _ := os.ReadFile(path + "-wal")
	if !bytes.Equal(beforeDB, afterDB) || !bytes.Equal(beforeWAL, afterWAL) {
		t.Fatal("read modified archive database or WAL")
	}
}

func TestReadOnlyRejectsLinkedSharedMemory(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "directory"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "archive.db")
			writer := openTestStore(t, path)
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(t.TempDir(), "unrelated")
			before := []byte("unrelated file must remain intact")
			if err := os.WriteFile(target, before, 0o600); err != nil {
				t.Fatal(err)
			}
			var err error
			if kind == "symlink" {
				err = os.Symlink(target, path+"-shm")
			} else if kind == "hardlink" {
				err = os.Link(target, path+"-shm")
			} else {
				err = os.Mkdir(path+"-shm", 0o700)
			}
			if err != nil {
				t.Fatal(err)
			}
			reader, err := OpenReadOnly(t.Context(), path)
			if reader != nil {
				_ = reader.Close()
				t.Fatal("accepted an unsafe shared-memory sidecar")
			}
			var readErr *ReadError
			if !errors.As(err, &readErr) || readErr.Code != "archive_read_failed" {
				t.Fatalf("sidecar error = %v", err)
			}
			after, err := os.ReadFile(target)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("sidecar changed unrelated file: %q, %v", after, err)
			}
		})
	}
}

func TestReadOnlyPreservesWALBesideEmptyDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	before := []byte("WAL recovery data must not be removed")
	if err := os.WriteFile(path+"-wal", before, 0o600); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(t.Context(), path)
	if reader != nil {
		_ = reader.Close()
		t.Fatal("accepted an empty archive")
	}
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Code != "schema_unsupported" {
		t.Fatalf("empty archive error = %v", err)
	}
	after, err := os.ReadFile(path + "-wal")
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("empty archive discarded recovery WAL: %q, %v", after, err)
	}
}

func TestExactRecordRejectsAmbiguousIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.db")
	writer := openTestStore(t, path)
	// Simulate a damaged archive whose version marker survived lost constraints.
	if _, err := writer.db.Exec(`insert into messages(event_id,source_pk,chat_jid,msg_id,ts,from_me) values('one',1,'100','1',1,0),('two',2,'200','1',1,0);
alter table messages rename to original_messages; create table messages as select * from original_messages;
update messages set event_id='duplicate'; drop index idx_messages_event_id; create index idx_messages_event_id on messages(event_id)`); err != nil {
		t.Fatal(err)
	}
	reader, err := OpenReadOnly(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	_, _, err = reader.ExactRecord(t.Context(), "duplicate", 0, 0, "")
	var readErr *ReadError
	if !errors.As(err, &readErr) || readErr.Code != "ambiguous_identity" {
		t.Fatalf("error = %v", err)
	}
}
