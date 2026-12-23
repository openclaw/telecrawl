package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/openclaw/telecrawl/internal/store"
)

func TestTextOutputShowsControlCharactersAsCodes(t *testing.T) {
	want := store.Message{ChatName: "na\ame\u009b1m 👋🏽", Text: "one\ntwo\x7f\u2028 שלום"}
	for _, jsonOutput := range []bool{false, true} {
		var out bytes.Buffer
		if err := (&runtime{stdout: &out, json: jsonOutput}).print([]store.Message{want}); err != nil {
			t.Fatal(err)
		}
		var got []store.Message
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].ChatName != want.ChatName || got[0].Text != want.Text {
			t.Fatalf("json=%t: values changed: %#v", jsonOutput, got)
		}
		if !jsonOutput && (!strings.Contains(out.String(), `na\u0007me\u009b1m 👋🏽`) || !strings.Contains(out.String(), `one\ntwo\u007f\u2028 שלום`)) {
			t.Fatalf("text output = %q", out.String())
		}
	}
}

func TestEscapeControls(t *testing.T) {
	value := "a\tb\r\nc\x1b\u2029"
	if got, want := escapeText(value), "a\tb\nc\\u001b\\u2029"; got != want {
		t.Fatalf("escapeText = %q, want %q", got, want)
	}
}
