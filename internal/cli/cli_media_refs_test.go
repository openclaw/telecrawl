package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/openclaw/telecrawl/internal/store"
	"github.com/openclaw/telecrawl/internal/telegramdesktop"
)

func TestPreserveExistingMediaRefsUsesImportCache(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "telecrawl.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	now := time.Unix(1_800_000_000, 0).UTC()
	sourcePath := t.TempDir()
	archivedData := []byte("preserve-cache")
	archivedPath := writeContentAddressedMedia(t, filepath.Join(filepath.Dir(dbPath), "media"), archivedData)
	first := telegramdesktop.ImportResult{
		Stats: store.ImportStats{SourcePath: sourcePath, SourceIdentity: "test:preserve-cache", StartedAt: now, FinishedAt: now},
		Chats: []store.Chat{{JID: "100", Kind: "chat", Name: "saved media", LastMessageAt: now, MessageCount: 1}},
		Messages: []store.Message{{
			SourcePK:  9,
			ChatJID:   "100",
			ChatName:  "saved media",
			MessageID: "0:9",
			Timestamp: now,
			MediaType: "photo",
			MediaPath: archivedPath,
			MediaSize: int64(len(archivedData)),
		}},
	}
	if err := storeImportResult(ctx, st, &first, "", false, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	archivedPath = first.Messages[0].MediaPath

	_, refs, err := existingMediaRefs(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	incoming := []store.Message{{
		SourcePK:  9,
		ChatJID:   "100",
		ChatName:  "saved media",
		MessageID: "0:9",
		Timestamp: now,
	}}
	preserveExistingMediaRefs(incoming, refs)
	if incoming[0].MediaPath != archivedPath || incoming[0].MediaType != "photo" {
		t.Fatalf("first preserve = %+v, want cached media", incoming[0])
	}
	if err := os.Remove(archivedPath); err != nil {
		t.Fatal(err)
	}

	second := []store.Message{{
		SourcePK:  9,
		ChatJID:   "100",
		ChatName:  "saved media",
		MessageID: "0:9",
		Timestamp: now,
	}}
	preserveExistingMediaRefs(second, refs)
	if second[0].MediaPath != archivedPath {
		t.Fatalf("second preserve lost cached media path: %+v", second[0])
	}
}

func TestExistingMediaRefsLoadsEveryMediaRow(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "telecrawl.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	now := time.Unix(1_800_000_000, 0).UTC()
	sourcePath := t.TempDir()
	const rows = 60
	messages := make([]store.Message, rows)
	chats := []store.Chat{{JID: "100", Kind: "chat", Name: "bulk", LastMessageAt: now, MessageCount: rows}}
	mediaRoot := filepath.Join(filepath.Dir(dbPath), "media")
	for i := range messages {
		data := []byte{byte(i), byte(i + 1)}
		path := writeContentAddressedMedia(t, mediaRoot, data)
		messages[i] = store.Message{
			SourcePK:  int64(i + 1),
			ChatJID:   "100",
			ChatName:  "bulk",
			MessageID: filepath.Base(path),
			Timestamp: now.Add(time.Duration(i) * time.Second),
			Text:      "body",
			MediaType: "photo",
			MediaPath: path,
			MediaSize: int64(len(data)),
		}
	}
	first := telegramdesktop.ImportResult{
		Stats:    store.ImportStats{SourcePath: sourcePath, SourceIdentity: "test:bulk-media", StartedAt: now, FinishedAt: now},
		Chats:    chats,
		Messages: messages,
	}
	if err := storeImportResult(ctx, st, &first, "", false, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}

	_, refs, err := existingMediaRefs(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != rows {
		t.Fatalf("existing media refs = %d, want %d", len(refs), rows)
	}
}

func TestReimportMediaWithCollidingSourceKeys(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(root, "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	now := time.Unix(1800000000, 0).UTC()
	result := telegramdesktop.ImportResult{
		Stats: store.ImportStats{SourcePath: t.TempDir(), SourceIdentity: "test:collision", StartedAt: now, FinishedAt: now},
		Chats: []store.Chat{{JID: "100", Kind: "chat"}, {JID: "200", Kind: "chat"}},
		Messages: []store.Message{
			{SourcePK: 9, ChatJID: "100", MessageID: "0:9", Timestamp: now, MediaType: "photo"},
			{SourcePK: 9, ChatJID: "200", MessageID: "0:9", Timestamp: now, MediaType: "photo"},
			{SourcePK: 9, ChatJID: "200", MessageID: "1:9", Timestamp: now},
		},
	}
	for i := range 2 {
		result.Messages[i].MediaPath = writeContentAddressedMedia(t, filepath.Join(root, "media"), []byte{byte(i)})
		result.Messages[i].MediaSize = 1
	}
	if err := storeImportResult(ctx, st, &result, "", false, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	want := []string{result.Messages[0].MediaPath, result.Messages[1].MediaPath, ""}
	for i := range result.Messages {
		result.Messages[i].MediaPath = ""
		result.Messages[i].MediaSize = 0
	}
	if err := storeImportResult(ctx, st, &result, "", false, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	for i, m := range result.Messages {
		if m.MediaPath != want[i] {
			t.Errorf("chat %s message %s reused the wrong attachment", m.ChatJID, m.MessageID)
		}
	}

	// An older archive may contain multiple events for one source identity.
	duplicate := result.Messages[0]
	duplicate.EventID = "second-legacy-event"
	duplicate.MediaPath = want[1]
	if err := st.MergeAll(ctx, result.Stats, nil, result.Chats, nil, nil, nil, []store.Message{duplicate}); err != nil {
		t.Fatal(err)
	}
	_, refs, err := existingMediaRefs(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	key := store.MediaKey{SourcePK: 9, ChatJID: "100", MessageID: "0:9"}
	if _, ok := refs[key]; ok {
		t.Error("selected an ambiguous legacy attachment")
	}
}
