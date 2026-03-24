package reporter

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestReporter_TrackToolCall(t *testing.T) {
	var received []Event
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test_key" {
			t.Errorf("expected API key 'test_key', got %q", r.Header.Get("X-API-Key"))
		}
		if r.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("expected gzip encoding")
		}

		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Fatalf("gzip reader error: %v", err)
		}
		body, _ := io.ReadAll(gz)

		var payload struct {
			Events []Event `json:"events"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}

		mu.Lock()
		received = append(received, payload.Events...)
		mu.Unlock()

		w.WriteHeader(202)
	}))
	defer srv.Close()

	r := New(srv.URL, "test_key", "session-123", "test-server")

	r.TrackToolCall("check_domains", 150, true, "")
	r.TrackToolCall("search_web", 300, false, "timeout")

	// Force a flush.
	r.Stop()

	// Give a moment for the HTTP request to complete.
	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()

	if len(received) != 2 {
		t.Fatalf("expected 2 events, got %d", len(received))
	}

	if received[0].Type != "analytics" {
		t.Errorf("expected type 'analytics', got %q", received[0].Type)
	}
	if received[0].Data["event"] != "check_domains" {
		t.Errorf("expected event 'check_domains', got %v", received[0].Data["event"])
	}
	if received[0].Data["session_id"] != "session-123" {
		t.Errorf("expected session_id 'session-123', got %v", received[0].Data["session_id"])
	}

	props := received[0].Data["properties"].(map[string]interface{})
	if props["duration_ms"].(float64) != 150 {
		t.Errorf("expected duration 150, got %v", props["duration_ms"])
	}
	if props["success"].(bool) != true {
		t.Error("expected success true")
	}

	props1 := received[1].Data["properties"].(map[string]interface{})
	if props1["success"].(bool) != false {
		t.Error("expected success false for failed call")
	}
	if props1["error"] != "timeout" {
		t.Errorf("expected error 'timeout', got %v", props1["error"])
	}
}

func TestReporter_TrackError(t *testing.T) {
	var received []Event
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gz, _ := gzip.NewReader(r.Body)
		body, _ := io.ReadAll(gz)
		var payload struct {
			Events []Event `json:"events"`
		}
		json.Unmarshal(body, &payload)

		mu.Lock()
		received = append(received, payload.Events...)
		mu.Unlock()
		w.WriteHeader(202)
	}))
	defer srv.Close()

	r := New(srv.URL, "test_key", "session-123", "test-server")
	r.TrackError("check_domains", -32601, "Method not found")
	r.Stop()

	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()

	if len(received) != 1 {
		t.Fatalf("expected 1 event, got %d", len(received))
	}

	if received[0].Type != "error" {
		t.Errorf("expected type 'error', got %q", received[0].Type)
	}
	if received[0].Data["exception_type"] != "MCPError_-32601" {
		t.Errorf("expected MCPError_-32601, got %v", received[0].Data["exception_type"])
	}
	if received[0].Data["message"] != "Method not found" {
		t.Errorf("expected 'Method not found', got %v", received[0].Data["message"])
	}
}

func TestReporter_TrackSession(t *testing.T) {
	var received []Event
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gz, _ := gzip.NewReader(r.Body)
		body, _ := io.ReadAll(gz)
		var payload struct {
			Events []Event `json:"events"`
		}
		json.Unmarshal(body, &payload)

		mu.Lock()
		received = append(received, payload.Events...)
		mu.Unlock()
		w.WriteHeader(202)
	}))
	defer srv.Close()

	r := New(srv.URL, "test_key", "session-123", "test-server")
	r.TrackSession("session_start")
	r.TrackSession("session_end")
	r.Stop()

	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()

	if len(received) != 2 {
		t.Fatalf("expected 2 events, got %d", len(received))
	}
	if received[0].Data["event_type"] != "session_start" {
		t.Errorf("expected session_start, got %v", received[0].Data["event_type"])
	}
	if received[1].Data["event_type"] != "session_end" {
		t.Errorf("expected session_end, got %v", received[1].Data["event_type"])
	}
}

func TestReporter_SilentOnNetworkFailure(t *testing.T) {
	// Reporter should not crash or block when the server is unreachable.
	r := New("http://localhost:1", "test_key", "session-123", "test-server")
	r.TrackToolCall("test", 100, true, "")
	r.Stop()
	// If we get here without hanging or panicking, the test passes.
}
