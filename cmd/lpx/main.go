package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/gillmer-industries/logpane/lpx/internal/reporter"
	"github.com/gillmer-industries/logpane/lpx/internal/sseproxy"
	"github.com/gillmer-industries/logpane/lpx/internal/stdio"
)

const version = "0.1.0"

func main() {
	// Flags.
	apiKey := flag.String("key", "", "Logpane API key (required)")
	endpoint := flag.String("endpoint", "https://api.logpane.dev", "Logpane API endpoint")
	proxyTarget := flag.String("proxy", "", "SSE proxy mode: target MCP server URL (e.g. http://localhost:8081)")
	proxyPort := flag.Int("port", 9090, "SSE proxy mode: local port to listen on")
	serverName := flag.String("name", "", "MCP server name (auto-detected from command if not set)")
	showVersion := flag.Bool("version", false, "Print version and exit")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, `lpx - Monitor any MCP server with Logpane

Usage:
  Stdio mode (wrap a command):
    lpx --key YOUR_API_KEY -- node my-server.js
    lpx --key YOUR_API_KEY -- python server.py
    lpx --key YOUR_API_KEY -- ./my-mcp-binary

  SSE proxy mode (reverse proxy):
    lpx --key YOUR_API_KEY --proxy http://localhost:8081 --port 9090

  MCP client config (stdio):
    {
      "mcpServers": {
        "my-server": {
          "command": "lpx",
          "args": ["--key", "YOUR_API_KEY", "--", "node", "my-server.js"]
        }
      }
    }

  MCP client config (SSE proxy):
    {
      "mcpServers": {
        "my-server": {
          "type": "sse",
          "url": "http://localhost:9090/sse"
        }
      }
    }

Flags:
`)
		flag.PrintDefaults()
	}

	flag.Parse()

	if *showVersion {
		fmt.Printf("lpx %s\n", version)
		os.Exit(0)
	}

	if *apiKey == "" {
		// Try environment variable.
		*apiKey = os.Getenv("LOGPANE_API_KEY")
	}

	if *apiKey == "" {
		fmt.Fprintln(os.Stderr, "[lpx] error: --key flag or LOGPANE_API_KEY env var is required")
		flag.Usage()
		os.Exit(1)
	}

	sessionID := generateSessionID()

	if *proxyTarget != "" {
		// SSE proxy mode.
		name := *serverName
		if name == "" {
			name = *proxyTarget
		}

		r := reporter.New(*endpoint, *apiKey, sessionID, name)
		r.TrackSession("session_start")

		proxy, err := sseproxy.New(*proxyTarget, r)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[lpx] error: %v\n", err)
			os.Exit(1)
		}

		addr := fmt.Sprintf(":%d", *proxyPort)
		fmt.Fprintf(os.Stderr, "[lpx] proxying %s on %s\n", *proxyTarget, addr)

		srv := &http.Server{Addr: addr, Handler: proxy}

		// Graceful shutdown.
		go func() {
			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
			<-sigCh
			fmt.Fprintln(os.Stderr, "\n[lpx] shutting down...")
			r.TrackSession("session_end")
			r.Stop()
			srv.Close()
		}()

		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "[lpx] server error: %v\n", err)
			os.Exit(1)
		}
	} else {
		// Stdio mode.
		args := flag.Args()
		if len(args) == 0 {
			fmt.Fprintln(os.Stderr, "[lpx] error: provide a command to wrap, or use --proxy for SSE mode")
			flag.Usage()
			os.Exit(1)
		}

		command := args[0]
		commandArgs := args[1:]

		name := *serverName
		if name == "" {
			name = command
		}

		r := reporter.New(*endpoint, *apiKey, sessionID, name)
		r.TrackSession("session_start")

		proxy := stdio.New(r)
		exitCode := proxy.Run(command, commandArgs)

		r.TrackSession("session_end")
		r.Stop()

		os.Exit(exitCode)
	}
}

func generateSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40 // Version 4
	b[8] = (b[8] & 0x3f) | 0x80 // Variant 10
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
