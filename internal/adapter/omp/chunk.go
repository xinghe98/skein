// Package omp implements the adapter.Driver and adapter.SessionHandle contract
// for OMP (`omp --mode rpc`), supporting Protocol v2 Base64 chunk reassembly,
// delta-filtered streaming, bidirectional extension_ui_request approvals,
// mid-turn steering, model switching, and AccessMode transitions.
package omp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// DefaultMaxFrameBytes is OMP's maximum single-line frame size (1 MiB).
	DefaultMaxFrameBytes = 1 << 20 // 1,048,576

	// DefaultMaxReassembledFrameBytes is OMP Protocol v2's maximum reassembled frame size (64 MiB).
	DefaultMaxReassembledFrameBytes = 64 << 20 // 67,108,864

	maxInitialChunkAllocBytes = 4 << 20 // 4 MiB cap on initial buffer preallocation
)

type frameTypeProbe struct {
	Type string `json:"type"`
}

type rpcChunkEnvelope struct {
	Type       string  `json:"type"`
	ChunkID    string  `json:"chunkId"`
	Index      *int    `json:"index"`
	Count      *int    `json:"count"`
	ByteLength *int    `json:"byteLength"`
	Data       *string `json:"data"`
}

type activeChunkSequence struct {
	chunkID    string
	count      int
	byteLength int
	nextIndex  int
	buf        []byte
}

// chunkReassembler implements the normative OMP Protocol v2 `rpc_chunk` state machine
// specified in docs/harness-protocols.md Section 4.2 #3.
type chunkReassembler struct {
	maxReassembledBytes int
	active              *activeChunkSequence
}

func newChunkReassembler(maxReassembledBytes int) *chunkReassembler {
	if maxReassembledBytes <= 0 || maxReassembledBytes > DefaultMaxReassembledFrameBytes {
		maxReassembledBytes = DefaultMaxReassembledFrameBytes
	}
	return &chunkReassembler{
		maxReassembledBytes: maxReassembledBytes,
	}
}

func (r *chunkReassembler) setMaxReassembledBytes(limit int) {
	if limit > 0 && limit <= DefaultMaxReassembledFrameBytes {
		r.maxReassembledBytes = limit
	}
}

// FeedLine ingests one newline-delimited stdout line from OMP.
// When ready is true, frame holds a complete, UTF-8 validated JSON frame ready for dispatch.
// When ready is false and err is nil, the line was a valid intermediate `rpc_chunk` (or blank).
func (r *chunkReassembler) FeedLine(rawLine []byte) (frame []byte, ready bool, err error) {
	trimmed := bytes.TrimSpace(rawLine)
	if len(trimmed) == 0 {
		if r.active != nil {
			cid := r.active.chunkID
			r.active = nil
			return nil, false, protocol.NewRPCError(
				protocol.CodeParseError,
				protocol.ErrParseError,
				"omp rpc_chunk: unexpected blank frame during chunk reassembly",
				map[string]any{"chunk_id": cid},
			)
		}
		return nil, false, nil
	}

	if !utf8.Valid(trimmed) {
		r.active = nil
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			"omp wire frame is not valid UTF-8",
			nil,
		)
	}

	var probe frameTypeProbe
	if err := json.Unmarshal(trimmed, &probe); err != nil {
		r.active = nil
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			fmt.Sprintf("omp invalid JSON frame: %v", err),
			nil,
		)
	}

	if probe.Type != "rpc_chunk" {
		if r.active != nil {
			cid := r.active.chunkID
			expectedIdx := r.active.nextIndex
			r.active = nil
			return nil, false, protocol.NewRPCError(
				protocol.CodeParseError,
				protocol.ErrParseError,
				"omp rpc_chunk: unexpected interleaved frame before sequence completed",
				map[string]any{
					"chunk_id":       cid,
					"expected_index": expectedIdx,
					"interleaved":    probe.Type,
				},
			)
		}
		out := make([]byte, len(trimmed))
		copy(out, trimmed)
		return out, true, nil
	}

	var chunk rpcChunkEnvelope
	if err := json.Unmarshal(trimmed, &chunk); err != nil {
		r.active = nil
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			fmt.Sprintf("omp rpc_chunk decode failed: %v", err),
			nil,
		)
	}

	if chunk.ChunkID == "" || chunk.Index == nil || chunk.Count == nil || chunk.ByteLength == nil || chunk.Data == nil {
		r.active = nil
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			"omp rpc_chunk missing required metadata fields",
			map[string]any{"chunk_id": chunk.ChunkID},
		)
	}

	idx := *chunk.Index
	count := *chunk.Count
	byteLen := *chunk.ByteLength

	if count < 2 {
		r.active = nil
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			"omp rpc_chunk count must be >= 2",
			map[string]any{"chunk_id": chunk.ChunkID, "count": count},
		)
	}
	if byteLen <= 0 || byteLen > r.maxReassembledBytes {
		r.active = nil
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			"omp rpc_chunk byteLength out of allowed bounds",
			map[string]any{
				"chunk_id":    chunk.ChunkID,
				"byte_length": byteLen,
				"max_bytes":   r.maxReassembledBytes,
			},
		)
	}
	if idx < 0 || idx >= count {
		r.active = nil
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			"omp rpc_chunk index out of range",
			map[string]any{"chunk_id": chunk.ChunkID, "index": idx, "count": count},
		)
	}

	if r.active == nil {
		if idx != 0 {
			return nil, false, protocol.NewRPCError(
				protocol.CodeParseError,
				protocol.ErrParseError,
				"omp rpc_chunk sequence must start at index 0",
				map[string]any{"chunk_id": chunk.ChunkID, "index": idx},
			)
		}
		initCap := min(byteLen, maxInitialChunkAllocBytes)
		r.active = &activeChunkSequence{
			chunkID:    chunk.ChunkID,
			count:      count,
			byteLength: byteLen,
			nextIndex:  0,
			buf:        make([]byte, 0, initCap),
		}
	} else {
		if chunk.ChunkID != r.active.chunkID ||
			count != r.active.count ||
			byteLen != r.active.byteLength ||
			idx != r.active.nextIndex {
			prevID := r.active.chunkID
			expectedIdx := r.active.nextIndex
			r.active = nil
			return nil, false, protocol.NewRPCError(
				protocol.CodeParseError,
				protocol.ErrParseError,
				"omp rpc_chunk metadata or contiguous index mismatch",
				map[string]any{
					"expected_chunk_id": prevID,
					"got_chunk_id":      chunk.ChunkID,
					"expected_index":    expectedIdx,
					"got_index":         idx,
				},
			)
		}
	}

	decoded, err := base64.StdEncoding.DecodeString(*chunk.Data)
	if err != nil {
		cid := r.active.chunkID
		r.active = nil
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			fmt.Sprintf("omp rpc_chunk invalid base64 payload: %v", err),
			map[string]any{"chunk_id": cid, "index": idx},
		)
	}

	if len(r.active.buf)+len(decoded) > r.active.byteLength {
		cid := r.active.chunkID
		declared := r.active.byteLength
		got := len(r.active.buf) + len(decoded)
		r.active = nil
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			"omp rpc_chunk decoded payload exceeds declared byteLength",
			map[string]any{"chunk_id": cid, "byte_length": declared, "decoded_bytes": got},
		)
	}

	r.active.buf = append(r.active.buf, decoded...)
	r.active.nextIndex++

	if r.active.nextIndex < r.active.count {
		return nil, false, nil
	}

	completed := r.active
	r.active = nil

	if len(completed.buf) != completed.byteLength {
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			"omp rpc_chunk reassembled byte length does not match declared byteLength",
			map[string]any{
				"chunk_id":      completed.chunkID,
				"byte_length":   completed.byteLength,
				"decoded_bytes": len(completed.buf),
			},
		)
	}

	if !utf8.Valid(completed.buf) {
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			"omp rpc_chunk reassembled frame is not valid UTF-8",
			map[string]any{"chunk_id": completed.chunkID},
		)
	}

	var innerProbe frameTypeProbe
	if err := json.Unmarshal(completed.buf, &innerProbe); err != nil {
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			fmt.Sprintf("omp rpc_chunk reassembled payload is not valid JSON: %v", err),
			map[string]any{"chunk_id": completed.chunkID},
		)
	}
	if innerProbe.Type == "rpc_chunk" {
		return nil, false, protocol.NewRPCError(
			protocol.CodeParseError,
			protocol.ErrParseError,
			"omp rpc_chunk nested chunk frames are forbidden",
			map[string]any{"chunk_id": completed.chunkID},
		)
	}

	return completed.buf, true, nil
}

// CheckEOF verifies no partial `rpc_chunk` sequence was left dangling when stdout reached EOF.
func (r *chunkReassembler) CheckEOF() error {
	if r.active == nil {
		return nil
	}
	cid := r.active.chunkID
	gotIdx := r.active.nextIndex
	total := r.active.count
	r.active = nil
	return protocol.NewRPCError(
		protocol.CodeParseError,
		protocol.ErrParseError,
		"omp stdout closed mid-rpc_chunk sequence",
		map[string]any{"chunk_id": cid, "received_chunks": gotIdx, "expected_chunks": total},
	)
}
