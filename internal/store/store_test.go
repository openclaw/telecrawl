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

func TestSnapshotRoundTripPreservesTelegramStructure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 5, 9, 3, 17, 53, 0, time.UTC)
	data := SnapshotData{
		Contacts: []Contact{{
			JID:       "9",
			PeerType:  "user",
			Phone:     "+15551234567",
			FullName:  "Peter Example",
			FirstName: "Peter",
			LastName:  "Example",
			Username:  "peter",
			UpdatedAt: now,
		}},
		Chats: []Chat{{
			JID:           "-10042",
			Kind:          "channel",
			Name:          "coding",
			LastMessageAt: now,
			UnreadCount:   1,
			MessageCount:  2,
			FolderID:      "2",
			Forum:         true,
		}},
		Folders: []Folder{{
			ID:        "2",
			Title:     "Clawd",
			Emoticon:  "laptop",
			Color:     3,
			FlagsJSON: `{"groups":true}`,
		}},
		FolderChats: []FolderChat{{
			FolderID: "2",
			ChatJID:  "-10042",
			Position: 0,
		}},
		Topics: []Topic{{
			ChatJID:              "-10042",
			TopicID:              "17",
			Title:                "General",
			TopMessageID:         "17",
			IconColor:            0x6fb9f0,
			UnreadCount:          1,
			UnreadMentionsCount:  1,
			UnreadReactionsCount: 1,
			Pinned:               true,
			LastMessageAt:        now,
		}},
		Messages: []Message{{
			SourcePK:      1,
			ChatJID:       "-10042",
			ChatName:      "coding",
			MessageID:     "18",
			TopicID:       "17",
			ReplyToID:     "17",
			ThreadID:      "17",
			SenderJID:     "9",
			SenderName:    "Peter",
			Timestamp:     now,
			EditTime:      now.Add(time.Minute),
			Text:          "yo",
			MessageType:   "Message",
			MediaType:     "webpage",
			MediaTitle:    "GitHub",
			MediaSize:     123,
			MetadataType:  "web_page",
			MetadataTitle: "GitHub",
			MetadataURL:   "https://github.com/openclaw/telecrawl",
			MetadataJSON:  `{"url":"https://github.com/openclaw/telecrawl"}`,
			ForwardJSON:   `{"from_name":"someone"}`,
			ReactionsJSON: `{"results":[]}`,
			Views:         10,
			Forwards:      2,
			RepliesCount:  3,
			Pinned:        true,
		}},
	}

	source := openTestStore(t, filepath.Join(t.TempDir(), "source.db"))
	if err := source.ImportSnapshot(ctx, data, "tdata", now); err != nil {
		t.Fatal(err)
	}
	exported, err := source.ExportAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(exported.Folders); got != 1 {
		t.Fatalf("folders = %d, want 1", got)
	}
	if got := len(exported.FolderChats); got != 1 {
		t.Fatalf("folder chats = %d, want 1", got)
	}
	if got := len(exported.Topics); got != 1 {
		t.Fatalf("topics = %d, want 1", got)
	}
	if got := len(exported.Contacts); got != 1 {
		t.Fatalf("contacts = %d, want 1", got)
	}

	restored := openTestStore(t, filepath.Join(t.TempDir(), "restored.db"))
	if err := restored.ImportSnapshot(ctx, exported, "backup", now); err != nil {
		t.Fatal(err)
	}
	chats, err := restored.ChatsInFolder(ctx, "2", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 || chats[0].Name != "coding" || !chats[0].Forum {
		t.Fatalf("folder chats = %#v", chats)
	}
	topics, err := restored.ListTopics(ctx, "-10042", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(topics) != 1 || topics[0].TopicID != "17" || !topics[0].Pinned {
		t.Fatalf("topics = %#v", topics)
	}
	messages, err := restored.Messages(ctx, MessageFilter{ChatJID: "-10042", TopicID: "17", Pinned: true, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}
	msg := messages[0]
	if msg.ReplyToID != "17" || msg.ReactionsJSON == "" || msg.ForwardJSON == "" || msg.Views != 10 || !msg.Pinned || msg.MetadataType != "web_page" || msg.MetadataURL == "" {
		t.Fatalf("message metadata lost: %#v", msg)
	}
	hits, err := restored.Search(ctx, MessageFilter{Query: "yo", ChatJID: msg.ChatJID, TopicID: msg.TopicID})
	if err != nil || len(hits) != 1 || !strings.Contains(hits[0].Snippet, "[yo]") {
		t.Fatalf("search hit = %+v, %v", hits, err)
	}
	hits[0].Snippet = ""
	exact, _, err := restored.ExactRecord(ctx, msg.EventID, 0, 0, "")
	if err != nil || exact != msg || hits[0] != msg || len(exported.Messages) != 1 || exported.Messages[0] != msg {
		t.Fatalf("inconsistent message across list, search, exact and snapshot reads: %+v, %v", exact, err)
	}
	restoredExport, err := restored.ExportAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(restoredExport.Contacts) != 1 || restoredExport.Contacts[0].Phone != "+15551234567" || restoredExport.Contacts[0].PeerType != "user" {
		t.Fatalf("contact lost: %#v", restoredExport.Contacts)
	}
}

func openTestStore(t *testing.T, path string) *Store {
	t.Helper()
	st, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	})
	return st
}

func TestOpenMigratesSchema2MessageMetadataColumns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "schema2.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
create table messages (
	rowid integer primary key autoincrement,
	source_pk integer not null unique,
	chat_jid text not null,
	chat_name text,
	msg_id text not null,
	sender_jid text,
	sender_name text,
	ts integer not null,
	from_me integer not null,
	text text,
	raw_type integer not null default 0,
	message_type text,
	media_type text,
	media_title text,
	media_path text,
	media_url text,
	media_size integer,
	starred integer not null default 0,
	topic_id text,
	reply_to_msg_id text,
	reply_to_chat_jid text,
	thread_id text,
	edit_ts integer,
	forward_json text,
	reactions_json text,
	views integer not null default 0,
	forwards integer not null default 0,
	replies_count integer not null default 0,
	pinned integer not null default 0
);
insert into messages(source_pk,chat_jid,msg_id,ts,from_me,text,raw_type,starred)
values(7,'-10042','99',1234,0,'legacy payload',0,0);
pragma user_version = 2;
`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st := openTestStore(t, path)
	cols, err := columns(ctx, st.db, "messages")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"event_id", "metadata_type", "metadata_title", "metadata_url", "metadata_json", "deleted_at", "deletion_source", "deletion_reason"} {
		if !cols[name] {
			t.Fatalf("missing migrated column %q", name)
		}
	}
	var eventID, text string
	var sourcePK, ts int64
	if err := st.db.QueryRowContext(ctx, `select event_id,source_pk,ts,text from messages`).Scan(&eventID, &sourcePK, &ts, &text); err != nil {
		t.Fatal(err)
	}
	if eventID != stableMessageEventID("-10042", "99") || sourcePK != 7 || ts != 1234 || text != "legacy payload" {
		t.Fatalf("migrated message = event=%q source_pk=%d ts=%d text=%q", eventID, sourcePK, ts, text)
	}
	var baselineType, baselinePayload string
	if err := st.db.QueryRowContext(ctx, `select event_type,payload_json from message_revisions where message_event_id=?`, eventID).Scan(&baselineType, &baselinePayload); err != nil {
		t.Fatal(err)
	}
	if baselineType != "message_observed" || !strings.Contains(baselinePayload, "legacy payload") {
		t.Fatalf("legacy baseline = type %q payload %q", baselineType, baselinePayload)
	}
	if _, err := st.db.ExecContext(ctx, `insert into messages(event_id,source_pk,chat_jid,msg_id,ts,from_me,raw_type,starred) values(?,?,?,?,?,?,?,?)`, stableMessageEventID("-10042", "100"), sourcePK, "-10042", "100", ts+1, 0, 0, 0); err != nil {
		t.Fatalf("source_pk remained globally unique after migration: %v", err)
	}
	var version int
	if err := st.db.QueryRowContext(ctx, "pragma user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}
	identity := "test:telegram"
	if _, err := st.db.ExecContext(ctx, `insert into sync_state(key,value,updated_at) values('source_identity',?,?)`, identity, time.Now().UTC().Unix()); err != nil {
		t.Fatal(err)
	}
	fresh := openTestStore(t, filepath.Join(t.TempDir(), "fresh-v5.db"))
	updated := Message{SourcePK: 9001, ChatJID: "-10042", MessageID: "99", Timestamp: fromUnix(ts), EditTime: time.Now().UTC().Add(time.Hour), Text: "fresh v5 payload"}
	stats := ImportStats{SourcePath: t.TempDir(), SourcePathCanonical: true, SourceIdentity: identity, FinishedAt: time.Now().UTC()}
	if err := fresh.ReplaceAll(ctx, stats, nil, []Chat{{JID: "-10042", Kind: "chat"}}, nil, nil, nil, []Message{updated}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := fresh.ExportAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ImportSnapshot(ctx, snapshot, "fixture:fresh-v5", time.Now().UTC().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var familyRows int
	if err := st.db.QueryRowContext(ctx, `select count(*) from messages where chat_jid='-10042' and msg_id='99'`).Scan(&familyRows); err != nil {
		t.Fatal(err)
	}
	if familyRows != 1 {
		t.Fatalf("migrated/fresh snapshot identity family has %d rows, want 1", familyRows)
	}
}

func TestLegacyDuplicateEventIDOrderingMatchesMigrationAndSnapshotRestore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "event-order.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, `create table messages(
		rowid integer primary key autoincrement,
		event_id text,
		source_pk integer not null unique,
		chat_jid text not null,
		msg_id text not null
	);
	insert into messages(source_pk,chat_jid,msg_id) values(20,'100','duplicate');
	insert into messages(source_pk,chat_jid,msg_id) values(10,'100','duplicate');`); err != nil {
		t.Fatal(err)
	}
	if err := backfillMessageEventIDs(ctx, db); err != nil {
		t.Fatal(err)
	}
	migrated := map[int64]string{}
	rows, err := db.QueryContext(ctx, `select source_pk,event_id from messages`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var sourcePK int64
		var eventID string
		if err := rows.Scan(&sourcePK, &eventID); err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		migrated[sourcePK] = eventID
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	snapshot := SnapshotData{Messages: []Message{
		{SourcePK: 20, ChatJID: "100", MessageID: "duplicate"},
		{SourcePK: 10, ChatJID: "100", MessageID: "duplicate"},
	}}
	snapshot.NormalizeLegacyEventIDs()
	for _, message := range snapshot.Messages {
		if migrated[message.SourcePK] != message.EventID {
			t.Fatalf("source_pk %d migration event %q != snapshot event %q", message.SourcePK, migrated[message.SourcePK], message.EventID)
		}
	}
}

func TestOpenMigratesSchema1BeforeCreatingTopicIndex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "schema1.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
create table chats (
	id integer primary key,
	kind text not null,
	name text,
	username text,
	last_message_at integer,
	unread_count integer not null default 0,
	message_count integer not null default 0
);
create table contacts (
	jid text primary key,
	phone text,
	full_name text,
	first_name text,
	last_name text,
	business_name text,
	username text,
	lid text,
	about_text text,
	updated_at integer
);
create table messages (
	rowid integer primary key autoincrement,
	source_pk integer not null unique,
	chat_jid text not null,
	chat_name text,
	msg_id text not null,
	sender_jid text,
	sender_name text,
	ts integer not null,
	from_me integer not null,
	text text,
	raw_type integer not null default 0,
	message_type text,
	media_type text,
	media_title text,
	media_path text,
	media_url text,
	media_size integer,
	starred integer not null default 0
);
create index idx_messages_chat_ts on messages(chat_jid, ts);
pragma user_version = 1;
`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st := openTestStore(t, path)
	cols, err := columns(ctx, st.db, "messages")
	if err != nil {
		t.Fatal(err)
	}
	if !cols["topic_id"] {
		t.Fatal("missing migrated topic_id column")
	}
	var indexName string
	if err := st.db.QueryRowContext(ctx, `select name from sqlite_master where type='index' and name='idx_messages_chat_topic_ts'`).Scan(&indexName); err != nil {
		t.Fatal(err)
	}
	if indexName != "idx_messages_chat_topic_ts" {
		t.Fatalf("topic index = %q", indexName)
	}
	var version int
	if err := st.db.QueryRowContext(ctx, "pragma user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != schemaVersion {
		t.Fatalf("user_version = %d, want %d", version, schemaVersion)
	}
}

func TestMessagesToleratesNullableOptionalFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := openTestStore(t, filepath.Join(t.TempDir(), "nullable-messages.db"))
	if _, err := st.db.ExecContext(ctx, `insert into messages(event_id,source_pk,chat_jid,msg_id,ts,from_me,raw_type,starred) values(?,?,?,?,?,?,?,?)`, stableMessageEventID("42", "1"), 1, "42", "1", unix(time.Date(2026, 6, 6, 12, 0, 0, 0, time.UTC)), 0, 0, 0); err != nil {
		t.Fatal(err)
	}

	messages, err := st.Messages(ctx, MessageFilter{ChatJID: "42", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}
	if !messages[0].EditTime.IsZero() {
		t.Fatalf("edit time = %v, want zero", messages[0].EditTime)
	}
	if messages[0].ChatName != "" || messages[0].TopicID != "" || messages[0].ForwardJSON != "" {
		t.Fatalf("nullable fields not normalized: %#v", messages[0])
	}
}

func TestMergeAllPreservesHistoryOutsideImportWindow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 5, 9, 3, 17, 53, 0, time.UTC)
	later := now.Add(time.Hour)
	sourcePath := t.TempDir()

	st := openTestStore(t, filepath.Join(t.TempDir(), "upsert.db"))

	chatA := Chat{JID: "-1001", Kind: "channel", Name: "Chat A", LastMessageAt: now, UnreadCount: 1, MessageCount: 1, FolderID: "1", Forum: false}
	chatB := Chat{JID: "-1002", Kind: "group", Name: "Chat B", LastMessageAt: now, UnreadCount: 3, MessageCount: 2, FolderID: "2", Forum: true}
	topicA := Topic{ChatJID: "-1001", TopicID: "1", Title: "Topic A", LastMessageAt: now}
	topicB := Topic{ChatJID: "-1002", TopicID: "2", Title: "Topic B", LastMessageAt: now}
	fcA := FolderChat{FolderID: "1", ChatJID: "-1001", Position: 0}
	fcB := FolderChat{FolderID: "2", ChatJID: "-1002", Position: 1}
	msgA := Message{SourcePK: 1, ChatJID: "-1001", ChatName: "Chat A", MessageID: "1", SenderJID: "10", SenderName: "Alice", Timestamp: now, Text: "hello a", MessageType: "Message"}
	msgB1 := Message{SourcePK: 2, ChatJID: "-1002", ChatName: "Chat B", MessageID: "1", SenderJID: "20", SenderName: "Bob", Timestamp: now, Text: "hello b1", MessageType: "Message"}
	msgB2 := Message{SourcePK: 3, ChatJID: "-1002", ChatName: "Chat B", MessageID: "2", SenderJID: "20", SenderName: "Bob", Timestamp: later, Text: "hello b2", MessageType: "Message"}

	initial := ImportStats{SourcePath: sourcePath, SourcePathCanonical: true, SourceIdentity: "test:source", DBPath: st.Path(), Chats: 2, Messages: 3, StartedAt: now, FinishedAt: now}
	if err := st.ReplaceAll(
		ctx, initial,
		nil,
		[]Chat{chatA, chatB},
		[]Folder{{ID: "1", Title: "F1"}, {ID: "2", Title: "F2"}},
		[]FolderChat{fcA, fcB},
		[]Topic{topicA, topicB},
		[]Message{msgA, msgB1, msgB2},
	); err != nil {
		t.Fatal(err)
	}

	updatedChatA := Chat{JID: "-1001", Kind: "channel", Name: "Chat A Updated", LastMessageAt: later, UnreadCount: 5, MessageCount: 1, Forum: false}
	updatedMsgA := Message{SourcePK: 4, ChatJID: "-1001", ChatName: "Chat A Updated", MessageID: "2", SenderJID: "10", SenderName: "Alice", Timestamp: later, Text: "updated a", MessageType: "Message", MediaType: "photo", MediaTitle: "pic.jpg"}

	mergeStats := ImportStats{SourcePath: sourcePath, SourcePathCanonical: true, SourceIdentity: "test:source", DBPath: st.Path(), Chats: 1, Messages: 1, MediaMessages: 1, StartedAt: later, FinishedAt: later}
	if err := st.MergeAll(
		ctx, mergeStats,
		nil,
		[]Chat{updatedChatA},
		nil, nil,
		nil,
		[]Message{updatedMsgA},
	); err != nil {
		t.Fatal(err)
	}

	status, err := st.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Chats != 2 {
		t.Fatalf("chats = %d, want 2 (chat B preserved)", status.Chats)
	}
	if status.Messages != 4 {
		t.Fatalf("messages = %d, want 4 (all older messages preserved)", status.Messages)
	}
	if status.MediaMessages != 1 {
		t.Fatalf("media_messages = %d, want 1", status.MediaMessages)
	}
	if status.LastImportAt != later {
		t.Fatalf("last_import_at = %v, want %v", status.LastImportAt, later)
	}

	chats, err := st.ListChats(ctx, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 2 {
		t.Fatalf("chats list = %d, want 2", len(chats))
	}
	foundA, foundB := false, false
	for _, c := range chats {
		switch c.JID {
		case "-1001":
			foundA = true
			if c.Name != "Chat A Updated" {
				t.Fatalf("chat A name = %q, want %q", c.Name, "Chat A Updated")
			}
			if c.FolderID != "" {
				t.Fatalf("chat A folder_id = %q, want cleared", c.FolderID)
			}
			if c.MessageCount != 2 {
				t.Fatalf("chat A message_count = %d, want 2 retained rows", c.MessageCount)
			}
		case "-1002":
			foundB = true
			if c.Name != "Chat B" {
				t.Fatalf("chat B name = %q, want %q", c.Name, "Chat B")
			}
			if c.MessageCount != 2 {
				t.Fatalf("chat B message_count = %d, want 2", c.MessageCount)
			}
		}
	}
	if !foundA || !foundB {
		t.Fatalf("missing chats: A=%v B=%v", foundA, foundB)
	}

	msgAAll, err := st.Messages(ctx, MessageFilter{ChatJID: "-1001", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgAAll) != 2 {
		t.Fatalf("chat A messages = %d, want 2 (older + updated)", len(msgAAll))
	}
	if msgAAll[0].Text != "updated a" || msgAAll[1].Text != "hello a" {
		t.Fatalf("chat A messages = %#v, want updated and older messages", msgAAll)
	}

	msgBAll, err := st.Messages(ctx, MessageFilter{ChatJID: "-1002", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgBAll) != 2 {
		t.Fatalf("chat B messages = %d, want 2 (preserved)", len(msgBAll))
	}

	folders, err := st.ListFolders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 2 {
		t.Fatalf("folders = %d, want 2", len(folders))
	}

	fcsA, err := st.ChatsInFolder(ctx, "1", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(fcsA) != 1 || fcsA[0].JID != "-1001" {
		t.Fatalf("folder 1 chats = %v, want not-seen membership preserved", fcsA)
	}

	fcs, err := st.ChatsInFolder(ctx, "2", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(fcs) != 1 || fcs[0].JID != "-1002" {
		t.Fatalf("folder 2 chats = %v, want chat B only", fcs)
	}

	searchA, err := st.Search(ctx, MessageFilter{Query: "updated", ChatJID: "-1001", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(searchA) != 1 {
		t.Fatalf("FTS 'updated' in chat A = %d, want 1", len(searchA))
	}

	searchB, err := st.Search(ctx, MessageFilter{Query: "hello", ChatJID: "-1002", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(searchB) != 2 {
		t.Fatalf("FTS 'hello' in chat B = %d, want 2 (preserved)", len(searchB))
	}

	searchOld, err := st.Search(ctx, MessageFilter{Query: "hello a", ChatJID: "-1001", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(searchOld) != 1 {
		t.Fatalf("FTS 'hello a' in chat A = %d, want 1 (old FTS preserved)", len(searchOld))
	}

	var storedSourcePath string
	if err := st.db.QueryRowContext(ctx, `select value from sync_state where key='source_path'`).Scan(&storedSourcePath); err != nil {
		t.Fatal(err)
	}
	if storedSourcePath != mergeStats.SourcePath {
		t.Fatalf("source_path = %q, want %q", storedSourcePath, mergeStats.SourcePath)
	}
}

func TestMergeAllRejectsDifferentSource(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	st := openTestStore(t, filepath.Join(t.TempDir(), "source-guard.db"))
	sourceA := t.TempDir()
	sourceB := sourceA
	chat := Chat{JID: "100", Kind: "chat", Name: "fixture", LastMessageAt: now, MessageCount: 1}
	original := Message{SourcePK: 1, ChatJID: "100", ChatName: "fixture", MessageID: "1", Timestamp: now, Text: "original"}
	if err := st.ReplaceAll(ctx, ImportStats{SourcePath: sourceA, SourcePathCanonical: true, SourceIdentity: "test:a", FinishedAt: now}, nil, []Chat{chat}, nil, nil, nil, []Message{original}); err != nil {
		t.Fatal(err)
	}

	overwrite := original
	overwrite.Text = "wrong source"
	err := st.MergeAll(ctx, ImportStats{SourcePath: sourceB, SourcePathCanonical: true, SourceIdentity: "test:b", AdoptSource: true, FinishedAt: now}, nil, []Chat{chat}, nil, nil, nil, []Message{overwrite})
	if err == nil || !strings.Contains(err.Error(), "use --restore") {
		t.Fatalf("error = %v, want source mismatch requiring --restore", err)
	}
	messages, err := st.Messages(ctx, MessageFilter{ChatJID: "100", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Text != "original" {
		t.Fatalf("messages = %#v, want original preserved", messages)
	}
}

func TestMergeAllRequiresExplicitLegacySourceAdoption(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	st := openTestStore(t, filepath.Join(t.TempDir(), "legacy-source.db"))
	chat := Chat{JID: "100", Kind: "chat", Name: "fixture", LastMessageAt: now, MessageCount: 1}
	message := Message{SourcePK: 1, ChatJID: "100", ChatName: "fixture", MessageID: "1", Timestamp: now, Text: "original", MediaType: "photo", MediaTitle: "legacy photo", MediaPath: "/archive/photo", MediaURL: "https://example.com/photo", MediaSize: 123}
	if err := st.ReplaceAll(ctx, ImportStats{SourcePath: "relative-source", FinishedAt: now}, nil, []Chat{chat}, nil, nil, nil, []Message{message}); err != nil {
		t.Fatal(err)
	}

	canonicalSource := t.TempDir()
	message.Text = "updated"
	message.MediaType = ""
	message.MediaTitle = ""
	message.MediaPath = ""
	message.MediaURL = ""
	message.MediaSize = 0
	stats := ImportStats{SourcePath: canonicalSource, SourcePathCanonical: true, SourceIdentity: "test:current", FinishedAt: now.Add(time.Minute)}
	if err := st.MergeAll(ctx, stats, nil, []Chat{chat}, nil, nil, nil, []Message{message}); err == nil || !strings.Contains(err.Error(), "use --adopt-source") {
		t.Fatalf("error = %v, want explicit legacy adoption", err)
	}
	stats.AdoptSource = true
	if err := st.MergeAll(ctx, stats, nil, []Chat{chat}, nil, nil, nil, []Message{message}); err != nil {
		t.Fatal(err)
	}
	status, err := st.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.LastSource != canonicalSource {
		t.Fatalf("source_path = %q, want adopted %q", status.LastSource, canonicalSource)
	}
	var marker string
	if err := st.db.QueryRowContext(ctx, `select value from sync_state where key='source_path_canonical'`).Scan(&marker); err != nil {
		t.Fatal(err)
	}
	if marker != "1" {
		t.Fatalf("source_path_canonical = %q, want 1", marker)
	}
	var identity string
	if err := st.db.QueryRowContext(ctx, `select value from sync_state where key='source_identity'`).Scan(&identity); err != nil {
		t.Fatal(err)
	}
	if identity != "test:current" {
		t.Fatalf("source_identity = %q, want test:current", identity)
	}
	messages, err := st.Messages(ctx, MessageFilter{HasMedia: true, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].MediaPath != "/archive/photo" || messages[0].MediaURL != "https://example.com/photo" || messages[0].MediaSize != 123 {
		t.Fatalf("legacy media = %#v, want archived reference preserved", messages)
	}
	search, err := st.Search(ctx, MessageFilter{Query: "legacy photo", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(search) != 1 {
		t.Fatalf("legacy media FTS matches = %d, want 1", len(search))
	}
}

func TestMergeAllDoesNotAdoptMessageFreePopulatedLegacyArchive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	st := openTestStore(t, filepath.Join(t.TempDir(), "legacy-chat-only.db"))
	legacyChat := Chat{JID: "100", Kind: "chat", Name: "legacy"}
	if err := st.ReplaceAll(ctx, ImportStats{SourcePath: "relative-source", FinishedAt: now}, nil, []Chat{legacyChat}, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	incomingChat := Chat{JID: "200", Kind: "chat", Name: "incoming"}
	err := st.MergeAll(ctx, ImportStats{SourcePath: t.TempDir(), SourcePathCanonical: true, SourceIdentity: "test:current", FinishedAt: now}, nil, []Chat{incomingChat}, nil, nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "use --adopt-source") {
		t.Fatalf("error = %v, want unverifiable legacy source", err)
	}
	chats, err := st.ListChats(ctx, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 1 || chats[0].JID != "100" {
		t.Fatalf("chats = %#v, want legacy chat only", chats)
	}
}

func TestMergeAllExplicitlyAdoptsMessageFreeLegacySource(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	st := openTestStore(t, filepath.Join(t.TempDir(), "legacy-adopt.db"))
	legacyChat := Chat{JID: "100", Kind: "chat", Name: "legacy"}
	if err := st.ReplaceAll(ctx, ImportStats{SourcePath: "relative-source", FinishedAt: now}, nil, []Chat{legacyChat}, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	canonicalSource := t.TempDir()
	incomingChat := Chat{JID: "200", Kind: "chat", Name: "incoming"}
	stats := ImportStats{SourcePath: canonicalSource, SourcePathCanonical: true, SourceIdentity: "test:current", AdoptSource: true, FinishedAt: now}
	if err := st.MergeAll(ctx, stats, nil, []Chat{incomingChat}, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	status, err := st.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.LastSource != canonicalSource || status.Chats != 2 {
		t.Fatalf("status = %+v, want adopted source and both chats", status)
	}
}

func TestReplaceAllClearsCanonicalSourceMarker(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	st := openTestStore(t, filepath.Join(t.TempDir(), "replace-marker.db"))
	if err := st.ReplaceAll(ctx, ImportStats{SourcePath: t.TempDir(), SourcePathCanonical: true, SourceIdentity: "test:a", FinishedAt: now}, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceAll(ctx, ImportStats{SourcePath: "legacy", FinishedAt: now}, nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	var marker string
	err := st.db.QueryRowContext(ctx, `select value from sync_state where key='source_path_canonical'`).Scan(&marker)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("canonical marker = %q err=%v, want absent", marker, err)
	}
}

func TestMergeAllDoesNotInferFolderMembershipDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	st := openTestStore(t, filepath.Join(t.TempDir(), "folder-merge.db"))
	stats := ImportStats{SourcePath: t.TempDir(), SourcePathCanonical: true, SourceIdentity: "test:source", FinishedAt: now}
	chatA := Chat{JID: "100", Kind: "chat", Name: "A", FolderID: "1"}
	chatB := Chat{JID: "200", Kind: "chat", Name: "B", FolderID: "1"}
	if err := st.ReplaceAll(
		ctx, stats, nil,
		[]Chat{chatA, chatB},
		[]Folder{{ID: "1", Title: "Old"}},
		[]FolderChat{{FolderID: "1", ChatJID: "100"}, {FolderID: "1", ChatJID: "200"}},
		nil, nil,
	); err != nil {
		t.Fatal(err)
	}

	chatA.FolderID = "2"
	if err := st.MergeAll(
		ctx, stats, nil,
		[]Chat{chatA},
		[]Folder{{ID: "2", Title: "New"}},
		[]FolderChat{{FolderID: "2", ChatJID: "100"}},
		nil, nil,
	); err != nil {
		t.Fatal(err)
	}
	oldFolder, err := st.ChatsInFolder(ctx, "1", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(oldFolder) != 2 {
		t.Fatalf("old folder chats = %#v, want both not-seen memberships preserved", oldFolder)
	}
	newFolder, err := st.ChatsInFolder(ctx, "2", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(newFolder) != 1 || newFolder[0].JID != "100" {
		t.Fatalf("new folder chats = %#v, want imported chat A", newFolder)
	}
}

func TestRecentChatAndTopicListsAfterReopen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "recent.db")
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.db.ExecContext(ctx, `
drop index idx_chats_recent;
drop index idx_topics_recent;
insert into chats(id, kind, last_message_at, unread_count, deleted_at) values
(1,'user',null,1,null),(2,'user',40,0,null),(3,'user',30,1,null),(4,'user',50,1,1);
insert into topics(chat_jid,topic_id,pinned,last_message_at,deleted_at) values
('2','10',0,30,null),('2','9',0,30,null),('2','3',1,10,null),
('2','4',1,60,1),('1','5',1,70,null),('2','6',0,null,null);`)
	if closeErr := st.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	st, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	var indexes int
	if err := st.db.QueryRowContext(ctx, `select count(*) from sqlite_schema where type='index' and name in ('idx_chats_recent','idx_topics_recent')`).Scan(&indexes); err != nil || indexes != 2 {
		t.Fatalf("reopened indexes=%d err=%v", indexes, err)
	}
	for _, tc := range []struct {
		unread bool
		want   string
	}{{false, "2"}, {true, "3"}} {
		chats, err := st.ListChats(ctx, 1, tc.unread)
		if err != nil || len(chats) != 1 || chats[0].JID != tc.want {
			t.Fatalf("unread=%v: chats=%+v err=%v", tc.unread, chats, err)
		}
	}
	topics, err := st.ListTopics(ctx, "2", 2)
	if err != nil || len(topics) != 2 || topics[0].TopicID != "3" || topics[1].TopicID != "10" {
		t.Fatalf("topics=%+v err=%v", topics, err)
	}
}

func TestOpenRejectsNewerArchiveBeforeWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "newer.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("create table future(value text); pragma user_version = 6"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	contents := func() []byte {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := contents()
	if st, err := Open(t.Context(), path); err == nil {
		_ = st.Close()
		t.Fatal("opened newer archive")
	} else if !strings.Contains(err.Error(), "newer") {
		t.Fatal(err)
	}
	if !bytes.Equal(before, contents()) {
		t.Fatal("rejected archive changed on disk")
	}
}

func TestReopenCurrentArchiveAvoidsWritingUserVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.db")
	observer := openTestStore(t, path)
	version := func() int {
		var v int
		if err := observer.db.QueryRow("pragma data_version").Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := version()
	st, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if after := version(); after != before {
		t.Fatalf("reopen committed a write: version %d -> %d", before, after)
	}
}
