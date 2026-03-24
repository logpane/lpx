package reporter

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"
)

// Event is a Logpane event ready for ingestion.
type Event struct {
	Type      string                 `json:"type"`
	Timestamp string                 `json:"timestamp"`
	Data      map[string]interface{} `json:"data"`
}

// Reporter buffers events and flushes them to the Logpane API in batches.
type Reporter struct {
	endpoint  string
	apiKey    string
	queue     []Event
	mu        sync.Mutex
	client    *http.Client
	done      chan struct{}
	sessionID string
	serverName string
}

// New creates a new Reporter that sends events to the Logpane API.
func New(endpoint, apiKey, sessionID, serverName string) *Reporter {
	r := &Reporter{
		endpoint:   endpoint,
		apiKey:     apiKey,
		queue:      make([]Event, 0, 100),
		client:     &http.Client{Timeout: 10 * time.Second},
		done:       make(chan struct{}),
		sessionID:  sessionID,
		serverName: serverName,
	}
	go r.flushLoop()
	return r
}

// TrackToolCall records a tool call event.
func (r *Reporter) TrackToolCall(toolName string, durationMs int64, success bool, errMsg string) {
	data := map[string]interface{}{
		"event":      toolName,
		"event_type": "tool_call",
		"properties": map[string]interface{}{
			"tool_name":   toolName,
			"duration_ms": durationMs,
			"success":     success,
		},
		"session_id": r.sessionID,
		"context": map[string]interface{}{
			"sdk_version":  "0.1.0",
			"environment":  "production",
			"server_name":  r.serverName,
			"platform":     "mcp",
		},
	}

	if errMsg != "" {
		data["properties"].(map[string]interface{})["error"] = errMsg
	}

	r.enqueue(Event{
		Type:      "analytics",
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Data:      data,
	})
}

// TrackError records an MCP error event.
func (r *Reporter) TrackError(toolName string, code int, message string) {
	r.enqueue(Event{
		Type:      "error",
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Data: map[string]interface{}{
			"exception_type": fmt.Sprintf("MCPError_%d", code),
			"message":        message,
			"handled":        false,
			"session_id":     r.sessionID,
			"device_context": map[string]interface{}{
				"sdk_version":  "0.1.0",
				"environment":  "production",
				"server_name":  r.serverName,
				"platform":     "mcp",
				"tool_name":    toolName,
			},
		},
	})
}

// TrackSession records a session start or end event.
func (r *Reporter) TrackSession(eventType string) {
	r.enqueue(Event{
		Type:      "analytics",
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Data: map[string]interface{}{
			"event":      eventType,
			"event_type": eventType,
			"session_id": r.sessionID,
			"context": map[string]interface{}{
				"sdk_version":  "0.1.0",
				"environment":  "production",
				"server_name":  r.serverName,
				"platform":     "mcp",
			},
		},
	})
}

// Stop flushes remaining events and shuts down the reporter.
func (r *Reporter) Stop() {
	close(r.done)
	r.flush()
}

func (r *Reporter) enqueue(event Event) {
	r.mu.Lock()
	r.queue = append(r.queue, event)
	r.mu.Unlock()
}

func (r *Reporter) flushLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			r.flush()
		case <-r.done:
			return
		}
	}
}

func (r *Reporter) flush() {
	r.mu.Lock()
	if len(r.queue) == 0 {
		r.mu.Unlock()
		return
	}
	batch := r.queue
	r.queue = make([]Event, 0, 100)
	r.mu.Unlock()

	payload, err := json.Marshal(map[string]interface{}{
		"events": batch,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "[lpx] failed to marshal events: %v\n", err)
		return
	}

	// Gzip compress.
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(payload); err != nil {
		fmt.Fprintf(os.Stderr, "[lpx] gzip error: %v\n", err)
		return
	}
	gz.Close()

	url := r.endpoint + "/v1/ingest"
	req, err := http.NewRequest("POST", url, &buf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[lpx] request error: %v\n", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("X-API-Key", r.apiKey)

	resp, err := r.client.Do(req)
	if err != nil {
		// Silently drop -- lpx must never interfere with the MCP server.
		return
	}
	resp.Body.Close()
}
