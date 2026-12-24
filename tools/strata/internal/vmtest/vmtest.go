// Package vmtest fakes a Dart VM service over WebSocket JSON-RPC for tests.
package vmtest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

// End is how the fake carries on once a request is handled.
type End int

// The ways a connection carries on.
const (
	Keep  End = iota
	Close     // close with a normal WebSocket closure
	Drop      // reset the connection with no close frame
)

// Call is one JSON-RPC request the fake received, with the means to answer it.
type Call struct {
	ID, Method string
	Params     struct{ IsolateID string }

	ctx  context.Context
	conn *websocket.Conn
}

// Send writes v as one JSON message.
func (c Call) Send(v any) {
	b, _ := json.Marshal(v)
	_ = c.conn.Write(c.ctx, websocket.MessageText, b)
}

// Reply answers c with result and keeps the connection.
func (c Call) Reply(result any) End {
	c.Send(map[string]any{"jsonrpc": "2.0", "id": c.ID, "result": result})
	return Keep
}

// Fail answers c with a JSON-RPC error and keeps the connection.
func (c Call) Fail(code int, message string) End {
	c.Send(map[string]any{"jsonrpc": "2.0", "id": c.ID, "error": map[string]any{"code": code, "message": message}})
	return Keep
}

// Serve calls handle for each request until it ends the connection or the
// client leaves, and returns the fake's ws:// URL.
func Serve(t *testing.T, handle func(Call) End) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			_, b, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			call := Call{ctx: r.Context(), conn: conn}
			if json.Unmarshal(b, &call) != nil {
				continue
			}
			switch handle(call) {
			case Keep:
			case Close:
				_ = conn.Close(websocket.StatusNormalClosure, "done")
				return
			case Drop:
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}
