package devtools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeBrowser speaks enough DevTools to be told apart from the real one by nobody here.
func fakeBrowser(t *testing.T) (port int, drop func()) {
	t.Helper()
	conns := make(chan *conn, 4)
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"webSocketDebuggerUrl":"ws://%s/devtools/browser/x"}`, u.Host)
	})
	mux.HandleFunc("/devtools/browser/x", func(w http.ResponseWriter, r *http.Request) {
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", acceptKey(r.Header.Get("Sec-WebSocket-Key")))
		rw.Flush()
		ws := &conn{c: c, r: bufio.NewReader(rw)}
		conns <- ws
		ws.write(opPing, []byte("hi"))
		for {
			b, err := ws.read()
			if err != nil {
				return
			}
			var m struct {
				ID      int    `json:"id"`
				Method  string `json:"method"`
				Session string `json:"sessionId"`
				Params  struct {
					Expression string `json:"expression"`
				} `json:"params"`
			}
			json.Unmarshal(b, &m)
			ws.write(opText, []byte(`{"method":"Some.event","params":{}}`))
			result := `{}`
			switch m.Method {
			case "Target.getTargets":
				result = `{"targetInfos":[{"targetId":"a","type":"page","url":"https://x/"},{"targetId":"w","type":"service_worker"}]}`
			case "Target.attachToTarget":
				result = `{"sessionId":"s1"}`
			case "Runtime.evaluate":
				if m.Session != "s1" {
					result = `{"exceptionDetails":{"text":"no session"}}`
				} else if m.Params.Expression == "boom" {
					result = `{"result":{},"exceptionDetails":{"text":"Uncaught","exception":{"description":"Error: boom\n at x"}}}`
				} else {
					v, _ := json.Marshal(m.Params.Expression)
					result = `{"result":{"value":` + string(v) + `}}`
				}
			case "Page.navigate":
				ws.write(opText, []byte(fmt.Sprintf(`{"id":%d,"error":{"message":"nope"}}`, m.ID)))
				continue
			}
			ws.write(opText, []byte(fmt.Sprintf(`{"id":%d,"result":%s}`, m.ID, result)))
		}
	})
	port, _ = strconv.Atoi(u.Port())
	return port, func() { (<-conns).close() }
}

func TestClient(t *testing.T) {
	port, drop := fakeBrowser(t)
	c := &Client{Port: port}
	ctx := context.Background()
	tabs, err := c.Tabs(ctx)
	if err != nil || len(tabs) != 1 || tabs[0].ID != "a" {
		t.Fatalf("Tabs = %+v, %v", tabs, err)
	}
	for _, n := range []int{5, 200, 70000} { // the three frame sizes
		want := strings.Repeat("ñ", n)
		var got string
		if err := c.Eval(ctx, "a", want, &got); err != nil || got != want {
			t.Errorf("Eval with %d runes: %v", n, err)
		}
	}
	if err := c.Eval(ctx, "a", "boom", nil); err == nil || !strings.Contains(err.Error(), "Error: boom") || strings.Contains(err.Error(), "at x") {
		t.Errorf("page error = %v", err)
	}
	if err := c.Navigate(ctx, "a", "x"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("protocol error = %v", err)
	}
	drop() // the browser restarts
	time.Sleep(50 * time.Millisecond)
	if _, err := c.Tabs(ctx); err != nil {
		t.Errorf("did not reconnect: %v", err)
	}
}

func TestNoBrowser(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	if err := (&Client{Port: port}).Connect(context.Background()); !errors.Is(err, ErrClosed) {
		t.Errorf("something else on the port: %v", err)
	}
	srv.Close()
	if err := (&Client{Port: port}).Connect(context.Background()); !errors.Is(err, ErrClosed) {
		t.Errorf("nothing on the port: %v", err)
	}
}
