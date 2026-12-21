package postbox

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"
)

func TestDecodePopulatedArrays(t *testing.T) {
	object := fixtureObject(fixtureKVString("x", "first"), 1)
	other := fixtureObject(fixtureKVString("x", "second"), 2)
	first := map[string]any{"@type": int64(1), "x": "first", objectOrderKey: []string{"x"}}
	second := map[string]any{"@type": int64(2), "x": "second", objectOrderKey: []string{"x"}}
	for _, tc := range []struct {
		name    string
		kind    byte
		payload []byte
		want    []any
	}{
		{"int32", 6, []byte{0xff, 0xff, 0xff, 0xff, 2, 0, 0, 0}, []any{int64(-1), int64(2)}},
		{"int64", 7, binary.LittleEndian.AppendUint64(nil, 1<<48), []any{int64(1 << 48)}},
		{"objects", 8, bytes.Join([][]byte{object, other}, nil), []any{first, second}},
		{"pairs", 9, bytes.Join([][]byte{other, object}, nil), []any{[]any{second, first}}},
		{"strings", 12, fixtureString("example"), []any{"example"}},
		{"bytes", 13, fixtureBytes([]byte{1, 2}), []any{[]byte{1, 2}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := binary.LittleEndian.AppendUint32([]byte{1, 'x', tc.kind}, uint32(len(tc.want)))
			encoded := append(header, tc.payload...)
			if _, err := DecodeEntries(encoded[:len(encoded)-1]); err == nil {
				t.Fatal("truncated array accepted")
			}
			entries, err := DecodeEntries(encoded)
			if err != nil {
				t.Fatal(err)
			}
			clear(encoded)
			if len(entries) != 1 || !reflect.DeepEqual(entries[0].Value, tc.want) {
				t.Fatalf("decoded entries = %#v, want %#v", entries, tc.want)
			}
		})
	}
}
