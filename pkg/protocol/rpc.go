package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

const (
	// JSONRPCVersion is the wire version required on all RPC frames.
	JSONRPCVersion = "2.0"
	// SchemaVersion identifies the skein canonical protocol revision.
	SchemaVersion = "v1"
)

// ID represents a JSON-RPC 2.0 request/response identifier (string or int64).
type ID struct {
	str   string
	num   int64
	isStr bool
	valid bool
}

// StringID constructs a string-typed JSON-RPC ID.
func StringID(s string) ID {
	return ID{str: s, isStr: true, valid: true}
}

// IntID constructs an integer-typed JSON-RPC ID.
func IntID(n int64) ID {
	return ID{num: n, isStr: false, valid: true}
}

// IsZero reports whether the ID is unset/null.
func (id ID) IsZero() bool {
	return !id.valid
}

// String returns a canonical string representation suitable for map keys.
func (id ID) String() string {
	if !id.valid {
		return ""
	}
	if id.isStr {
		return "s:" + id.str
	}
	return "n:" + strconv.FormatInt(id.num, 10)
}

// RawValue returns the underlying string or int64 value, or nil if unset.
func (id ID) RawValue() any {
	if !id.valid {
		return nil
	}
	if id.isStr {
		return id.str
	}
	return id.num
}

// MarshalJSON encodes the ID as a JSON string, integer, or null.
func (id ID) MarshalJSON() ([]byte, error) {
	if !id.valid {
		return []byte("null"), nil
	}
	if id.isStr {
		return json.Marshal(id.str)
	}
	return strconv.AppendInt(nil, id.num, 10), nil
}

// UnmarshalJSON decodes a JSON string, integer, or null into ID.
func (id *ID) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*id = ID{}
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*id = StringID(s)
		return nil
	}
	var n int64
	if err := json.Unmarshal(trimmed, &n); err != nil {
		return fmt.Errorf("protocol: invalid JSON-RPC id %s: %w", string(trimmed), err)
	}
	*id = IntID(n)
	return nil
}

// Request is a JSON-RPC 2.0 request frame (expects a Response when ID != nil).
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *ID             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Notification is a server-pushed or one-way JSON-RPC 2.0 frame without an ID.
type Notification struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is a JSON-RPC 2.0 response frame carrying either Result or Error.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      ID              `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// Validate checks basic JSON-RPC 2.0 structural invariants on a Request.
func (r *Request) Validate() error {
	if r.JSONRPC != JSONRPCVersion {
		return errors.New("protocol: jsonrpc must be \"2.0\"")
	}
	if r.Method == "" {
		return errors.New("protocol: method must not be empty")
	}
	return nil
}

// NewRequest marshals params and creates a JSON-RPC 2.0 Request.
func NewRequest(id ID, method string, params any) (*Request, error) {
	raw, err := marshalOptional(params)
	if err != nil {
		return nil, err
	}
	idCopy := id
	return &Request{
		JSONRPC: JSONRPCVersion,
		ID:      &idCopy,
		Method:  method,
		Params:  raw,
	}, nil
}

// NewNotification marshals params and creates a JSON-RPC 2.0 Notification.
func NewNotification(method string, params any) (*Notification, error) {
	raw, err := marshalOptional(params)
	if err != nil {
		return nil, err
	}
	return &Notification{
		JSONRPC: JSONRPCVersion,
		Method:  method,
		Params:  raw,
	}, nil
}

// NewResponse marshals result and creates a successful JSON-RPC 2.0 Response.
func NewResponse(id ID, result any) (*Response, error) {
	raw, err := marshalOptional(result)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	return &Response{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Result:  raw,
	}, nil
}

// NewErrorResponse creates a failed JSON-RPC 2.0 Response.
func NewErrorResponse(id ID, rpcErr *RPCError) *Response {
	return &Response{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Error:   rpcErr,
	}
}

func marshalOptional(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	if raw, ok := v.(json.RawMessage); ok {
		return raw, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}
