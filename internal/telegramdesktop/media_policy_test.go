package telegramdesktop

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	querymessages "github.com/gotd/td/telegram/query/messages"
	"github.com/gotd/td/tg"
	"github.com/openclaw/telecrawl/internal/store"
	postboxpkg "github.com/openclaw/telecrawl/internal/telegramdesktop/postbox"
)

func TestTDataMediaPolicyCountsOccurrences(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, tc := range []struct {
		name                            string
		age                             time.Duration
		size                            int64
		disabled, cached                bool
		wantAge, wantSize, wantAttempts int
	}{
		{"age wins over size", 2 * time.Hour, 2048, false, false, 2, 0, 2},
		{"size", time.Minute, 2048, false, false, 0, 2, 2},
		{"exact boundaries", time.Hour, 1024, false, false, 0, 0, 2},
		{"unknown size", time.Minute, 0, false, false, 0, 0, 2},
		{"cached", 2 * time.Hour, 2048, false, true, 0, 0, 0},
		{"disabled", 2 * time.Hour, 2048, true, false, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			s := tdataImportSession{
				raw: tg.NewClient(telegram.InvokeFunc(func(context.Context, bin.Encoder, bin.Decoder) error {
					calls.Add(1)
					return errors.New("synthetic download stopped")
				})),
				opts:         ImportOptions{FetchMedia: !tc.disabled, FetchMediaMaxAge: time.Hour, FetchMediaMaxBytes: 1024, mediaPolicyNow: now},
				mediaTempDir: t.TempDir(),
			}
			s.opts.ExistingMediaRefs = make(map[store.MediaKey]store.MediaRef)
			for id := 1; id <= 2; id++ {
				key := store.MediaKey{SourcePK: stableTDataSourcePK("42", id), ChatJID: "42", MessageID: strconv.Itoa(id)}
				if !tc.cached {
					key.ChatJID = "another chat"
				}
				s.opts.ExistingMediaRefs[key] = store.MediaRef{MediaKey: key, MediaPath: "retained", MediaSize: tc.size}
				message := &tg.Message{ID: id, Date: int(now.Add(-tc.age).Unix()), Media: &tg.MessageMediaDocument{Document: &tg.Document{ID: 99, Size: tc.size}}}
				got := s.convertMessage(context.Background(), tdataDialog{chatID: "42"}, querymessages.Elem{Msg: message})
				if tc.cached && got.MediaPath != "retained" {
					t.Fatalf("cached binary changed: %+v", got)
				}
			}
			if s.remoteMedia.ExcludedAge != tc.wantAge || s.remoteMedia.ExcludedSize != tc.wantSize || s.remoteMedia.Attempted != tc.wantAttempts {
				t.Fatalf("policy counters = %+v", s.remoteMedia)
			}
			if (tc.wantAge+tc.wantSize > 0 || tc.cached || tc.disabled) && calls.Load() != 0 {
				t.Fatalf("excluded/cached/disabled media made %d remote calls", calls.Load())
			}
			if tc.wantAge+tc.wantSize > 0 && (s.remoteMedia.Missing != 2 || s.remoteMedia.Unavailable != 2) {
				t.Fatalf("existing outcomes changed: %+v", s.remoteMedia)
			}
		})
	}
}

func TestPostboxMediaPolicyCountsBeforeAuthorization(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	messages := []postboxpkg.MessageRecord{
		{AccountID: "fixture", RawChatID: 42, MessageID: "0:1", TS: now.Add(-2 * time.Hour).Unix(), MediaType: "photo", ReferencedMediaIDs: []postboxpkg.MediaRef{{}}},
		{AccountID: "fixture", RawChatID: 42, MessageID: "0:2", TS: now.Add(-2 * time.Hour).Unix(), MediaType: "photo", ReferencedMediaIDs: []postboxpkg.MediaRef{{}}},
		{AccountID: "fixture", RawChatID: 42, MessageID: "0:3", TS: now.Add(-time.Hour).Unix(), MediaType: "photo", ReferencedMediaIDs: []postboxpkg.MediaRef{{}}},
	}
	stats := downloadPostboxRemoteMedia(context.Background(), messages, nil, t.TempDir(), ImportOptions{FetchMedia: true, FetchMediaMaxAge: time.Hour, mediaPolicyNow: now})
	if stats.ExcludedAge != 2 || stats.ExcludedSize != 0 || stats.Candidates != 1 || stats.Attempted != 0 || stats.Unavailable != 1 {
		t.Fatalf("policy/authorization counters = %+v", stats)
	}
}

func TestMediaPolicyReportingJSONAndClock(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	opts := freezeMediaPolicyClock(ImportOptions{}, now)
	opts = freezeMediaPolicyClock(opts, now.Add(time.Hour))
	if !mediaPolicyReferenceTime(opts).Equal(now) {
		t.Fatal("policy reference time advanced during import")
	}
	for _, enabled := range []bool{false, true} {
		opts.FetchMedia = enabled
		report := mediaPolicyReporting(opts, postboxRemoteMediaStats{})
		data, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{`"version":1`, `"counting_unit":"remote_media_candidate_occurrence"`, `"enabled":`, `"remote_media_excluded_age":0`, `"remote_media_excluded_size":0`} {
			if !strings.Contains(string(data), field) {
				t.Fatalf("missing %s in %s", field, data)
			}
		}
	}
}
