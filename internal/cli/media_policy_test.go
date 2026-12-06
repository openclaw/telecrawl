package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/openclaw/telecrawl/internal/store"
)

func TestPrintMediaPolicyReporting(t *testing.T) {
	stats := store.ImportStats{MediaPolicyReporting: store.MediaPolicyReporting{
		Version: 1, CountingUnit: "remote_media_candidate_occurrence", Enabled: true,
		RemoteMediaExcludedAge: 2, RemoteMediaExcludedSize: 3,
	}}
	for _, asJSON := range []bool{false, true} {
		var out bytes.Buffer
		r := &runtime{stdout: &out, json: asJSON}
		if err := r.print(stats); err != nil {
			t.Fatal(err)
		}
		if asJSON {
			var got store.ImportStats
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.MediaPolicyReporting != stats.MediaPolicyReporting {
				t.Fatalf("JSON policy report = %+v, error=%v", got.MediaPolicyReporting, err)
			}
		} else {
			for _, field := range []string{"media_policy_excluded_age: 2", "media_policy_excluded_size: 3"} {
				if !strings.Contains(out.String(), field) {
					t.Fatalf("missing %q in %s", field, out.String())
				}
			}
		}
	}
}
