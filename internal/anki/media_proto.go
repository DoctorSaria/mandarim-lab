package anki

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/klauspost/compress/zstd"
)

// MediaEntry represents one item in Anki's v21b Protobuf media manifest.
type MediaEntry struct {
	Filename string
	Size     int64
	SHA1     []byte
}

// DecodeMediaManifest decompresses the zstd-compressed Anki media manifest and parses its Protobuf entries.
func DecodeMediaManifest(zstdCompressed []byte) ([]MediaEntry, error) {
	dec, err := zstd.NewReader(bytes.NewReader(zstdCompressed))
	if err != nil {
		return nil, fmt.Errorf("falha ao criar decoder zstd para media: %w", err)
	}
	defer dec.Close()

	raw, err := io.ReadAll(dec)
	if err != nil {
		return nil, fmt.Errorf("falha ao descomprimir manifesto media: %w", err)
	}
	return DecodeMediaManifestRaw(raw)
}

// DecodeMediaManifestRaw parses raw Protobuf wire bytes of repeated MediaEntry messages (field 1).
func DecodeMediaManifestRaw(raw []byte) ([]MediaEntry, error) {
	var entries []MediaEntry
	pos := 0
	for pos < len(raw) {
		tag, n := binary.Uvarint(raw[pos:])
		if n <= 0 {
			return nil, fmt.Errorf("varint inválido no manifesto media em offset %d", pos)
		}
		pos += n

		fieldNum := tag >> 3
		wireType := tag & 0x7

		if fieldNum == 1 && wireType == 2 {
			length, ln := binary.Uvarint(raw[pos:])
			if ln <= 0 {
				return nil, fmt.Errorf("comprimento inválido no manifesto media em offset %d", pos)
			}
			pos += ln
			end := pos + int(length)
			if end > len(raw) || end < pos {
				return nil, fmt.Errorf("entrada protobuf truncada em offset %d", pos)
			}
			entry, err := decodeMediaEntry(raw[pos:end])
			if err != nil {
				return nil, err
			}
			entries = append(entries, entry)
			pos = end
			continue
		}

		next, err := skipWireField(raw, pos, wireType)
		if err != nil {
			return nil, fmt.Errorf("falha ao pular campo raiz %d: %w", fieldNum, err)
		}
		pos = next
	}
	return entries, nil
}

func decodeMediaEntry(buf []byte) (MediaEntry, error) {
	var entry MediaEntry
	pos := 0
	for pos < len(buf) {
		tag, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return entry, fmt.Errorf("varint inválido em MediaEntry em offset %d", pos)
		}
		pos += n

		fieldNum := tag >> 3
		wireType := tag & 0x7

		switch {
		case fieldNum == 1 && wireType == 2:
			val, next, err := readBytesField(buf, pos)
			if err != nil {
				return entry, err
			}
			entry.Filename = string(val)
			pos = next
		case fieldNum == 2 && wireType == 0:
			val, ln := binary.Uvarint(buf[pos:])
			if ln <= 0 {
				return entry, fmt.Errorf("varint size inválido em offset %d", pos)
			}
			entry.Size = int64(val)
			pos += ln
		case fieldNum == 3 && wireType == 2:
			val, next, err := readBytesField(buf, pos)
			if err != nil {
				return entry, err
			}
			entry.SHA1 = append([]byte(nil), val...)
			pos = next
		default:
			next, err := skipWireField(buf, pos, wireType)
			if err != nil {
				return entry, fmt.Errorf("falha ao pular campo %d em MediaEntry: %w", fieldNum, err)
			}
			pos = next
		}
	}
	return entry, nil
}

func readBytesField(buf []byte, pos int) ([]byte, int, error) {
	length, n := binary.Uvarint(buf[pos:])
	if n <= 0 {
		return nil, 0, fmt.Errorf("varint length inválido em offset %d", pos)
	}
	pos += n
	end := pos + int(length)
	if end > len(buf) || end < pos {
		return nil, 0, fmt.Errorf("campo bytes truncado em offset %d", pos)
	}
	return buf[pos:end], end, nil
}

func skipWireField(buf []byte, pos int, wireType uint64) (int, error) {
	switch wireType {
	case 0:
		_, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return 0, fmt.Errorf("varint inválido ao pular campo")
		}
		return pos + n, nil
	case 1:
		if pos+8 > len(buf) {
			return 0, fmt.Errorf("fixed64 truncado")
		}
		return pos + 8, nil
	case 2:
		length, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return 0, fmt.Errorf("length-delimited inválido")
		}
		end := pos + n + int(length)
		if end > len(buf) || end < pos {
			return 0, fmt.Errorf("length-delimited truncado")
		}
		return end, nil
	case 5:
		if pos+4 > len(buf) {
			return 0, fmt.Errorf("fixed32 truncado")
		}
		return pos + 4, nil
	default:
		return 0, fmt.Errorf("wire type protobuf não suportado: %d", wireType)
	}
}
