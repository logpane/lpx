package stdio

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/gillmer-industries/logpane/lpx/internal/jsonrpc"
	"github.com/gillmer-industries/logpane/lpx/internal/reporter"
)

// Proxy wraps an MCP server process, intercepting stdin/stdout JSON-RPC traffic.
//
// The proxy is fully transparent: every byte passes through unmodified.
// It reads JSON-RPC messages from the stream to extract tool call analytics.
type Proxy struct {
	reporter *reporter.Reporter

	// Track in-flight tool calls by request ID for latency measurement.
	inflight   map[string]inflightCall
	inflightMu sync.Mutex
}

type inflightCall struct {
	toolName  string
	startedAt time.Time
}

// New creates a new stdio proxy.
func New(r *reporter.Reporter) *Proxy {
	return &Proxy{
		reporter: r,
		inflight: make(map[string]inflightCall),
	}
}

// Run spawns the MCP server command and proxies its stdio.
// It returns the exit code of the child process.
func (p *Proxy) Run(command string, args []string) int {
	cmd := exec.Command(command, args...)
	cmd.Stderr = os.Stderr

	// Set up stdin pipe: our stdin -> child stdin (intercepting requests).
	childStdin, err := cmd.StdinPipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[lpx] failed to create stdin pipe: %v\n", err)
		return 1
	}

	// Set up stdout pipe: child stdout -> our stdout (intercepting responses).
	childStdout, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[lpx] failed to create stdout pipe: %v\n", err)
		return 1
	}

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "[lpx] failed to start command: %v\n", err)
		return 1
	}

	var wg sync.WaitGroup
	wg.Add(2)

	// Forward stdin -> child stdin, intercepting requests.
	go func() {
		defer wg.Done()
		defer childStdin.Close()
		p.intercept(os.Stdin, childStdin, true)
	}()

	// Forward child stdout -> stdout, intercepting responses.
	go func() {
		defer wg.Done()
		p.intercept(childStdout, os.Stdout, false)
	}()

	wg.Wait()

	if err := cmd.Wait(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode()
		}
		return 1
	}

	return 0
}

// intercept copies data from src to dst line by line, parsing JSON-RPC messages.
// MCP over stdio uses newline-delimited JSON.
func (p *Proxy) intercept(src io.Reader, dst io.Writer, isRequest bool) {
	scanner := bufio.NewScanner(src)
	// MCP messages can be large (e.g. tool results with lots of data).
	scanner.Buffer(make([]byte, 0, 1024*1024), 10*1024*1024)

	for scanner.Scan() {
		line := scanner.Bytes()

		// Always forward the line immediately -- never block the MCP protocol.
		_, _ = dst.Write(line)
		_, _ = dst.Write([]byte("\n"))

		// Try to parse as JSON-RPC in the background.
		// Make a copy since scanner reuses the buffer.
		lineCopy := make([]byte, len(line))
		copy(lineCopy, line)

		go p.processMessage(lineCopy, isRequest)
	}
}

func (p *Proxy) processMessage(data []byte, isRequest bool) {
	msg := jsonrpc.Parse(data)
	if msg == nil {
		return
	}

	if isRequest && msg.IsToolCall() {
		tc := msg.ToolCall()
		if tc == nil {
			return
		}

		p.inflightMu.Lock()
		p.inflight[msg.IDString()] = inflightCall{
			toolName:  tc.Name,
			startedAt: time.Now(),
		}
		p.inflightMu.Unlock()
		return
	}

	if !isRequest && msg.IsResponse() {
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
}
