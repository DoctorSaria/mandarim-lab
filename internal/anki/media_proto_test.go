package anki

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func encodeVarint(v uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	return buf[:n]
}

func buildMediaProtobuf(entries []MediaEntry) []byte {
	var root bytes.Buffer
	for _, e := range entries {
		var item bytes.Buffer
		// field 1: filename (wire 2)
		item.Write(encodeVarint((1 << 3) | 2))
		item.Write(encodeVarint(uint64(len(e.Filename))))
		item.WriteString(e.Filename)
		// field 2: size (wire 0)
		item.Write(encodeVarint((2 << 3) | 0))
		item.Write(encodeVarint(uint64(e.Size)))
		// field 3: sha1 (wire 2)
		if len(e.SHA1) > 0 {
			item.Write(encodeVarint((3 << 3) | 2))
			item.Write(encodeVarint(uint64(len(e.SHA1))))
			item.Write(e.SHA1)
		}

		b := item.Bytes()
		root.Write(encodeVarint((1 << 3) | 2))
		root.Write(encodeVarint(uint64(len(b))))
		root.Write(b)
	}
	return root.Bytes()
}

func TestDecodeMediaManifest(t *testing.T) {
	want := []MediaEntry{
		{Filename: "cmn-的.mp3", Size: 4512, SHA1: []byte{1, 2, 3, 4}},
		{Filename: "_pleco.png", Size: 4038, SHA1: []byte{9, 8, 7}},
		{Filename: "cmn-发展.mp3", Size: 3890, SHA1: []byte{5, 6}},
	}

	raw := buildMediaProtobuf(want)
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatalf("zstd.NewWriter failed: %v", err)
	}
	compressed := enc.EncodeAll(raw, nil)
	_ = enc.Close()

	got, err := DecodeMediaManifest(compressed)
	if err != nil {
		t.Fatalf("DecodeMediaManifest failed: %v", err)
	}

	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Filename != want[i].Filename || got[i].Size != want[i].Size || !bytes.Equal(got[i].SHA1, want[i].SHA1) {
			t.Fatalf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
