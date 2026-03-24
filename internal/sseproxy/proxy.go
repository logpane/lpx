package sseproxy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gillmer-industries/logpane/lpx/internal/jsonrpc"
	"github.com/gillmer-industries/logpane/lpx/internal/reporter"
)

// Proxy is a reverse proxy for SSE-based MCP servers.
// It forwards all HTTP traffic transparently while intercepting JSON-RPC
// messages to extract tool call analytics.
type Proxy struct {
	target   *url.URL
	reporter *reporter.Reporter
	proxy    *httputil.ReverseProxy

	inflight   map[string]inflightCall
	inflightMu sync.Mutex
}

type inflightCall struct {
	toolName  string
	startedAt time.Time
}

// New creates a new SSE reverse proxy.
func New(targetURL string, r *reporter.Reporter) (*Proxy, error) {
	target, err := url.Parse(targetURL)
	if err != nil {
		return nil, fmt.Errorf("invalid target URL: %w", err)
	}

	p := &Proxy{
		target:   target,
		reporter: r,
		inflight: make(map[string]inflightCall),
	}

	p.proxy = &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.Host = target.Host
		},
		ModifyResponse: func(resp *http.Response) error {
			// For SSE responses, wrap the body to intercept events.
			contentType := resp.Header.Get("Content-Type")
			if strings.Contains(contentType, "text/event-stream") {
				resp.Body = p.wrapSSEBody(resp.Body)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			fmt.Fprintf(os.Stderr, "[lpx] proxy error: %v\n", err)
			w.WriteHeader(http.StatusBadGateway)
		},
	}

	return p, nil
}

// ServeHTTP handles all proxied requests.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Intercept POST requests to /message (JSON-RPC requests from client).
	if r.Method == "POST" && isMessageEndpoint(r.URL.Path) {
		p.interceptRequest(w, r)
		return
	}

	// Everything else (including /sse) is proxied transparently.
	p.proxy.ServeHTTP(w, r)
}

// interceptRequest reads the request body to extract tool call info,
// then forwards it to the target.
func (p *Proxy) interceptRequest(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil {
		p.proxy.ServeHTTP(w, r)
		return
	}

	// Parse the JSON-RPC message.
	msg := jsonrpc.Parse(body)
	if msg != nil && msg.IsToolCall() {
		tc := msg.ToolCall()
		if tc != nil {
			p.inflightMu.Lock()
			p.inflight[msg.IDString()] = inflightCall{
				toolName:  tc.Name,
				startedAt: time.Now(),
			}
			p.inflightMu.Unlock()
		}
	}

	// Restore the body and forward.
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	p.proxy.ServeHTTP(w, r)
}

// wrapSSEBody wraps an SSE response body to intercept JSON-RPC responses.
func (p *Proxy) wrapSSEBody(body io.ReadCloser) io.ReadCloser {
	pr, pw := io.Pipe()

	go func() {
		defer body.Close()
		defer pw.Close()

		scanner := bufio.NewScanner(body)
		scanner.Buffer(make([]byte, 0, 1024*1024), 10*1024*1024)

		for scanner.Scan() {
			line := scanner.Text()

			// Forward every line immediately.
			fmt.Fprintln(pw, line)

			// SSE data lines start with "data: ".
			if strings.HasPrefix(line, "data: ") {
				data := line[6:]
				go p.processResponse([]byte(data))
			}
		}
	}()

	return pr
}

func (p *Proxy) processResponse(data []byte) {
	// SSE data can be a JSON-RPC response or a notification wrapper.
	// Try direct parse first.
	msg := jsonrpc.Parse(data)

	// If not a direct JSON-RPC message, try unwrapping MCP SSE envelope.
	if msg == nil {
		var envelope struct {
			Result json.RawMessage `json:"result"`
			Error  *jsonrpc.RPCError `json:"error"`
			ID     json.RawMessage `json:"id"`
			JSONRPC string         `json:"jsonrpc"`
		}
		if err := json.Unmarshal(data, &envelope); err == nil && envelope.JSONRPC == "2.0" {
			msg = &jsonrpc.Message{
				JSONRPC: envelope.JSONRPC,
				ID:      envelope.ID,
				Result:  envelope.Result,
				Error:   envelope.Error,
			}
		}
	}

	if msg == nil || !msg.IsResponse() {
		return
	}

	id := msg.IDString()
	if id == "" {
		return
	}

	p.inflightMu.Lock()
	call, ok := p.inflight[id]
	if ok {
		delete(p.inflight, id)
	}
	p.inflightMu.Unlock()

	if !ok {
		return
	}

	duration := time.Since(call.startedAt).Milliseconds()

	if msg.Error != nil {
		p.reporter.TrackToolCall(call.toolName, duration, false, msg.Error.Message)
		p.reporter.TrackError(call.toolName, msg.Error.Code, msg.Error.Message)
	} else {
		p.reporter.TrackToolCall(call.toolName, duration, true, "")
	}
}

func isMessageEndpoint(path string) bool {
	return path == "/message" || strings.HasSuffix(path, "/message")
}
