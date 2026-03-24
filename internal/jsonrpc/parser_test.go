package jsonrpc

import (
	"testing"
)

func TestParse_ValidRequest(t *testing.T) {
	data := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"check_domains","arguments":{"domain":"example.com"}}}`)
	msg := Parse(data)

	if msg == nil {
		t.Fatal("expected non-nil message")
	}
	if !msg.IsRequest() {
		t.Error("expected request")
	}
	if !msg.IsToolCall() {
		t.Error("expected tool call")
	}
	if msg.IsResponse() {
		t.Error("should not be a response")
	}
}

func TestParse_ValidResponse(t *testing.T) {
	data := []byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"hello"}]}}`)
	msg := Parse(data)

	if msg == nil {
		t.Fatal("expected non-nil message")
	}
	if msg.IsRequest() {
		t.Error("should not be a request")
	}
	if !msg.IsResponse() {
		t.Error("expected response")
	}
}

func TestParse_ErrorResponse(t *testing.T) {
	data := []byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"Method not found"}}`)
	msg := Parse(data)

	if msg == nil {
		t.Fatal("expected non-nil message")
	}
	if !msg.IsResponse() {
		t.Error("expected response")
	}
	if msg.Error == nil {
		t.Fatal("expected error")
	}
	if msg.Error.Code != -32601 {
		t.Errorf("expected code -32601, got %d", msg.Error.Code)
	}
	if msg.Error.Message != "Method not found" {
		t.Errorf("expected 'Method not found', got %q", msg.Error.Message)
	}
}

func TestParse_InvalidJSON(t *testing.T) {
	msg := Parse([]byte(`not json`))
	if msg != nil {
		t.Error("expected nil for invalid JSON")
	}
}

func TestParse_NotJSONRPC(t *testing.T) {
	msg := Parse([]byte(`{"hello":"world"}`))
	if msg != nil {
		t.Error("expected nil for non-JSONRPC message")
	}
}

func TestParse_WrongVersion(t *testing.T) {
	msg := Parse([]byte(`{"jsonrpc":"1.0","id":1,"method":"test"}`))
	if msg != nil {
		t.Error("expected nil for wrong version")
	}
}

func TestToolCall(t *testing.T) {
	data := []byte(`{"jsonrpc":"2.0","id":42,"method":"tools/call","params":{"name":"search_web","arguments":{"query":"test"}}}`)
	msg := Parse(data)

	tc := msg.ToolCall()
	if tc == nil {
		t.Fatal("expected tool call params")
	}
	if tc.Name != "search_web" {
		t.Errorf("expected tool name 'search_web', got %q", tc.Name)
	}
	if tc.Arguments["query"] != "test" {
		t.Errorf("expected argument query='test', got %v", tc.Arguments["query"])
	}
}

func TestToolCall_NotAToolCall(t *testing.T) {
	data := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	msg := Parse(data)

	tc := msg.ToolCall()
	if tc != nil {
		t.Error("expected nil for non-tool-call")
	}
}

func TestIsToolList(t *testing.T) {
	data := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	msg := Parse(data)

	if !msg.IsToolList() {
		t.Error("expected tool list")
	}
	if msg.IsToolCall() {
		t.Error("should not be a tool call")
	}
}

func TestIDString(t *testing.T) {
	data := []byte(`{"jsonrpc":"2.0","id":42,"method":"test"}`)
	msg := Parse(data)

	if msg.IDString() != "42" {
		t.Errorf("expected '42', got %q", msg.IDString())
	}
}

func TestIDString_StringID(t *testing.T) {
	data := []byte(`{"jsonrpc":"2.0","id":"abc-123","method":"test"}`)
	msg := Parse(data)

	if msg.IDString() != `"abc-123"` {
		t.Errorf("expected '\"abc-123\"', got %q", msg.IDString())
	}
}

func TestIDString_NoID(t *testing.T) {
	data := []byte(`{"jsonrpc":"2.0","method":"notifications/test"}`)
	msg := Parse(data)

	if msg.IDString() != "" {
		t.Errorf("expected empty string, got %q", msg.IDString())
	}
}
