// Package devtools drives a Chromium browser (Brave, Chrome, Edge) that is already open,
// through its DevTools port on this machine.
package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ErrClosed means the browser is not listening on its DevTools port.
var ErrClosed = errors.New("browser not reachable")

const callTimeout = 8 * time.Second

// Client keeps one connection to the browser and one session per tab. It reconnects by itself.
type Client struct {
	Port int

	connecting sync.Mutex
	mu         sync.Mutex
	ws         *conn
	seq        int
	wait       map[int]chan reply
	sessions   map[string]string
}

type reply struct {
	result json.RawMessage
	err    error
}

// Tab is an open page.
type Tab struct {
	ID    string `json:"targetId"`
	Type  string `json:"type"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Connect makes sure there is a live connection.
func (c *Client) Connect(ctx context.Context) error {
	c.connecting.Lock()
	defer c.connecting.Unlock()
	c.mu.Lock()
	up := c.ws != nil
	c.mu.Unlock()
	if up {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/json/version", c.Port), nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClosed, err)
	}
	defer resp.Body.Close()
	var v struct {
		URL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&v); err != nil || v.URL == "" {
		return fmt.Errorf("%w: port %d is not a browser", ErrClosed, c.Port)
	}
	ws, err := dial(ctx, v.URL)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClosed, err)
	}
	c.mu.Lock()
	c.ws, c.wait, c.sessions = ws, map[int]chan reply{}, map[string]string{}
	c.mu.Unlock()
	go c.listen(ws)
	return nil
}

// Close drops the connection; the browser stays open.
func (c *Client) Close() {
	c.mu.Lock()
	ws := c.ws
	c.mu.Unlock()
	if ws != nil {
		ws.close()
	}
}

func (c *Client) listen(ws *conn) {
	for {
		b, err := ws.read()
		if err != nil {
			ws.close()
			c.mu.Lock()
			if c.ws == ws {
				c.ws = nil
				for id, ch := range c.wait {
					delete(c.wait, id)
					ch <- reply{err: ErrClosed}
				}
			}
			c.mu.Unlock()
			return
		}
		var m struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(b, &m) != nil || m.ID == 0 {
			continue // an event
		}
		c.mu.Lock()
		ch := c.wait[m.ID]
		delete(c.wait, m.ID)
		c.mu.Unlock()
		if ch == nil {
			continue
		}
		r := reply{result: m.Result}
		if m.Error != nil {
			r.err = errors.New(m.Error.Message)
		}
		ch <- r
	}
}

type params map[string]any

func (c *Client) call(ctx context.Context, method string, p params, session string, out any) error {
	if err := c.Connect(ctx); err != nil {
		return err
	}
	ch := make(chan reply, 1)
	c.mu.Lock()
	ws := c.ws
	if ws == nil {
		c.mu.Unlock()
		return ErrClosed
	}
	c.seq++
	id := c.seq
	c.wait[id] = ch
	c.mu.Unlock()

	msg := map[string]any{"id": id, "method": method, "params": p}
	if p == nil {
		msg["params"] = params{}
	}
	if session != "" {
		msg["sessionId"] = session
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if err := ws.write(opText, b); err != nil {
		ws.close()
		return fmt.Errorf("%w: %v", ErrClosed, err)
	}
	t := time.NewTimer(callTimeout)
	defer t.Stop()
	select {
	case r := <-ch:
		if r.err != nil {
			return fmt.Errorf("%s: %w", method, r.err)
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(r.result, out)
	case <-t.C:
		err = fmt.Errorf("%s: timed out", method)
	case <-ctx.Done():
		err = ctx.Err()
	}
	c.mu.Lock()
	delete(c.wait, id)
	c.mu.Unlock()
	return err
}

// Tabs lists the open pages.
func (c *Client) Tabs(ctx context.Context) ([]Tab, error) {
	var r struct {
		T []Tab `json:"targetInfos"`
	}
	if err := c.call(ctx, "Target.getTargets", nil, "", &r); err != nil {
		return nil, err
	}
	pages := r.T[:0]
	for _, t := range r.T {
		if t.Type == "page" {
			pages = append(pages, t)
		}
	}
	return pages, nil
}

func (c *Client) session(ctx context.Context, tab string) (string, error) {
	c.mu.Lock()
	s := c.sessions[tab]
	c.mu.Unlock()
	if s != "" {
		return s, nil
	}
	var r struct {
		ID string `json:"sessionId"`
	}
	if err := c.call(ctx, "Target.attachToTarget", params{"targetId": tab, "flatten": true}, "", &r); err != nil {
		return "", err
	}
	c.mu.Lock()
	if c.sessions != nil {
		c.sessions[tab] = r.ID
	}
	c.mu.Unlock()
	return r.ID, nil
}

// Eval runs JavaScript in a tab, waits for a promise, and decodes its value into out.
func (c *Client) Eval(ctx context.Context, tab, expr string, out any) error {
	s, err := c.session(ctx, tab)
	if err != nil {
		return err
	}
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err = c.call(ctx, "Runtime.evaluate", params{"expression": expr, "returnByValue": true, "awaitPromise": true, "userGesture": true}, s, &r)
	if err != nil {
		if strings.Contains(err.Error(), "Session with given id not found") {
			c.mu.Lock()
			delete(c.sessions, tab)
			c.mu.Unlock()
		}
		return err
	}
	if e := r.Exception; e != nil {
		d, _, _ := strings.Cut(e.Exception.Description, "\n")
		return fmt.Errorf("page error: %s %s", e.Text, d)
	}
	if out == nil || len(r.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(r.Result.Value, out)
}

// Navigate loads a URL in a tab.
func (c *Client) Navigate(ctx context.Context, tab, url string) error {
	s, err := c.session(ctx, tab)
	if err != nil {
		return err
	}
	return c.call(ctx, "Page.navigate", params{"url": url}, s, nil)
}

// Open creates a tab and returns its id.
func (c *Client) Open(ctx context.Context, url string, background bool) (string, error) {
	var r struct {
		ID string `json:"targetId"`
	}
	err := c.call(ctx, "Target.createTarget", params{"url": url, "background": background}, "", &r)
	return r.ID, err
}

// CloseTab closes a tab.
func (c *Client) CloseTab(ctx context.Context, tab string) error {
	return c.call(ctx, "Target.closeTarget", params{"targetId": tab}, "", nil)
}

// Activate brings a tab to the front.
func (c *Client) Activate(ctx context.Context, tab string) error {
	return c.call(ctx, "Target.activateTarget", params{"targetId": tab}, "", nil)
}

// Fullscreen turns the tab's window into full screen, or back.
func (c *Client) Fullscreen(ctx context.Context, tab string, on bool) error {
	var w struct {
		ID     int `json:"windowId"`
		Bounds struct {
			State string `json:"windowState"`
		} `json:"bounds"`
	}
	if err := c.call(ctx, "Browser.getWindowForTarget", params{"targetId": tab}, "", &w); err != nil {
		return err
	}
	if on == (w.Bounds.State == "fullscreen") {
		return nil
	}
	state := "normal"
	if on {
		state = "fullscreen"
	}
	return c.call(ctx, "Browser.setWindowBounds", params{"windowId": w.ID, "bounds": params{"windowState": state}}, "", nil)
}
