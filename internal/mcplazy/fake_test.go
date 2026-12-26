package mcplazy

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The tests talk to a real process: this test binary, started again with
// MCPLAZY_FAKE set, is a small stdio MCP server.

func TestMain(m *testing.M) {
	if os.Getenv("MCPLAZY_FAKE") != "" {
		fakeServer()
		return
	}
	os.Exit(m.Run())
}

func fakeServer() {
	if f := os.Getenv("FAKE_STARTS"); f != "" {
		h, _ := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintf(h, "%d\n", os.Getpid())
		h.Close()
	}
	if msg := os.Getenv("FAKE_FAIL"); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(3)
	}
	if d, err := time.ParseDuration(os.Getenv("FAKE_SLOW")); err == nil {
		time.Sleep(d)
	}
	fmt.Println("a banner that is no message")
	out := json.NewEncoder(os.Stdout)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var m message
		if json.Unmarshal(in.Bytes(), &m) != nil || !m.isRequest() {
			continue
		}
		switch m.Method {
		case "initialize":
			_ = out.Encode(resultMessage(m.ID, json.RawMessage(`{"protocolVersion":"2024-11-05","capabilities":{"tools":{},"tasks":{}},"serverInfo":{"name":"fake","version":"1"},"instructions":"be nice"}`)))
		case "tools/list":
			tool := "ping"
			if data, err := os.ReadFile(os.Getenv("FAKE_TOOL_FILE")); err == nil {
				tool = strings.TrimSpace(string(data))
			}
			_ = out.Encode(resultMessage(m.ID, map[string]any{"tools": []map[string]any{{"name": tool, "inputSchema": map[string]any{"type": "object"}}}}))
		case "tools/call":
			var p struct {
				Name string            `json:"name"`
				Args map[string]string `json:"arguments"`
			}
			_ = json.Unmarshal(m.Params, &p)
			text := ""
			switch p.Name {
			case "die":
				os.Exit(4)
			case "sleep":
				d, _ := time.ParseDuration(p.Args["for"])
				time.Sleep(d)
			case "env":
				text = os.Getenv(p.Args["name"])
			case "cwd":
				text, _ = os.Getwd()
			case "ask":
				_ = out.Encode(message{JSONRPC: "2.0", ID: json.RawMessage(`"q1"`), Method: "roots/list"})
				for in.Scan() && !strings.Contains(in.Text(), `"q1"`) {
				}
				text = in.Text()
			default:
				text = fmt.Sprint(os.Getpid())
			}
			_ = out.Encode(resultMessage(m.ID, map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}))
		default:
			_ = out.Encode(errorMessage(m.ID, codeNoMethod, "no"))
		}
	}
	// Plenty of real servers do not notice that their client is gone.
	if os.Getenv("FAKE_STUBBORN") != "" {
		time.Sleep(time.Hour)
	}
}
