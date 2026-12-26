package mcplazy

import (
	"encoding/json"
	"fmt"
)

// message is one JSON-RPC message, with everything this package only passes
// on left as raw bytes.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

func (m message) isRequest() bool  { return m.Method != "" && hasID(m.ID) }
func (m message) isResponse() bool { return m.Method == "" && hasID(m.ID) }

func hasID(id json.RawMessage) bool { return len(id) > 0 && string(id) != "null" }

// JSON-RPC error codes.
const (
	codeInvalidRequest = -32600
	codeNoMethod       = -32601
	codeInternal       = -32603
)

func resultMessage(id json.RawMessage, result any) message {
	raw, ok := result.(json.RawMessage)
	if !ok {
		raw, _ = json.Marshal(result)
	}
	return message{JSONRPC: "2.0", ID: id, Result: raw}
}

func errorMessage(id json.RawMessage, code int, text string) message {
	raw, _ := json.Marshal(map[string]any{"code": code, "message": text})
	return message{JSONRPC: "2.0", ID: id, Error: raw}
}

func notification(method string, params any) message {
	m := message{JSONRPC: "2.0", Method: method}
	if params != nil {
		m.Params, _ = json.Marshal(params)
	}
	return m
}

// failure answers a request that could not be served. For a tool call it is a
// tool result with isError, because that is the form whose text reaches the
// model; a protocol error would only say the call failed.
func failure(req message, err error) message {
	if req.Method == "tools/call" {
		return resultMessage(req.ID, map[string]any{
			"isError": true,
			"content": []map[string]string{{"type": "text", "text": err.Error()}},
		})
	}
	return errorMessage(req.ID, codeInternal, err.Error())
}

// rpcError turns a server's error object into a Go error.
func rpcError(raw json.RawMessage) error {
	var e struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &e)
	return fmt.Errorf("%s (%d)", e.Message, e.Code)
}
