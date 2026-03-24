package jsonrpc

import "encoding/json"

// Message represents a JSON-RPC 2.0 message (request or response).
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError represents a JSON-RPC error object.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// ToolCallParams represents the params of a tools/call request.
type ToolCallParams struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments,omitempty"`
}

// Parse attempts to parse a JSON-RPC message from raw bytes.
// Returns nil if the data is not a valid JSON-RPC message.
func Parse(data []byte) *Message {
	var msg Message
	if err := json.Unmarshal(data, &msg); err != nil {
		return nil
	}
	if msg.JSONRPC != "2.0" {
		return nil
	}
	return &msg
}

// IsRequest returns true if this is a JSON-RPC request (has a method).
func (m *Message) IsRequest() bool {
	return m.Method != ""
}

// IsResponse returns true if this is a JSON-RPC response (has result or error).
func (m *Message) IsResponse() bool {
	return m.Result != nil || m.Error != nil
}

// IsToolCall returns true if this is a tools/call request.
func (m *Message) IsToolCall() bool {
	return m.Method == "tools/call"
}

// IsToolList returns true if this is a tools/list request.
func (m *Message) IsToolList() bool {
	return m.Method == "tools/list"
}

// ToolCall extracts the tool call parameters from a tools/call request.
func (m *Message) ToolCall() *ToolCallParams {
	if !m.IsToolCall() || m.Params == nil {
		return nil
	}
	var params ToolCallParams
	if err := json.Unmarshal(m.Params, &params); err != nil {
		return nil
	}
	return &params
}

// IDString returns the request ID as a string for correlation.
func (m *Message) IDString() string {
	if m.ID == nil {
		return ""
	}
	return string(m.ID)
}
