// Package hub keeps one WebSocket per open app and pushes live events:
// presence, transfer offers and progress, and pairing requests.
package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Message is the envelope for every WebSocket message, in both directions.
type Message struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

const (
	pingEvery    = 25 * time.Second
	writeTimeout = 10 * time.Second
	sendBuffer   = 64
)

type client struct {
	deviceID string
	role     string // owner | guest: decides which presence list it gets
	conn     *websocket.Conn
	send     chan []byte
	cancel   context.CancelFunc
}

// Hub tracks connected devices. A device counts as online while it has at
// least one open connection (one per open app window).
type Hub struct {
	log     *slog.Logger
	origins []string

	mu      sync.Mutex
	clients map[string]map[*client]struct{}

	// Presence builds the "presence" payload for a viewer with the given
	// role. It is called without the hub's lock held, so it may call Online.
	Presence func(ctx context.Context, role string) (any, error)
}

// New returns a hub that accepts WebSocket connections from the given
// origin host patterns, in addition to the request's own host.
func New(log *slog.Logger, originPatterns ...string) *Hub {
	return &Hub{log: log, origins: originPatterns, clients: map[string]map[*client]struct{}{}}
}

// Serve upgrades the request and runs the connection until it closes.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, deviceID, role string) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: h.origins})
	if err != nil {
		return // Accept has already written the error response.
	}
	ctx, cancel := context.WithCancel(r.Context())
	c := &client{deviceID: deviceID, role: role, conn: conn, send: make(chan []byte, sendBuffer), cancel: cancel}

	if first := h.add(c); first {
		h.BroadcastPresence(ctx)
	} else {
		h.sendPresence(ctx, c)
	}
	go h.writeLoop(ctx, c)
	go h.pingLoop(ctx, c)

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			break
		}
		var m Message
		if json.Unmarshal(data, &m) == nil && m.Type == "hello" {
			h.log.Debug("ws hello", "device", deviceID, "data", string(m.Data))
		}
	}

	cancel()
	_ = conn.CloseNow()
	if last := h.remove(c); last {
		h.BroadcastPresence(context.Background())
	}
}

func (h *Hub) writeLoop(ctx context.Context, c *client) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-c.send:
			wctx, done := context.WithTimeout(ctx, writeTimeout)
			err := c.conn.Write(wctx, websocket.MessageText, msg)
			done()
			if err != nil {
				c.cancel()
				return
			}
		}
	}
}

func (h *Hub) pingLoop(ctx context.Context, c *client) {
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pctx, done := context.WithTimeout(ctx, writeTimeout)
			err := c.conn.Ping(pctx)
			done()
			if err != nil {
				c.cancel()
				return
			}
		}
	}
}

func (h *Hub) add(c *client) (first bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := h.clients[c.deviceID]
	if set == nil {
		set = map[*client]struct{}{}
		h.clients[c.deviceID] = set
	}
	set[c] = struct{}{}
	return len(set) == 1
}

func (h *Hub) remove(c *client) (last bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := h.clients[c.deviceID]
	if _, ok := set[c]; !ok {
		return false
	}
	delete(set, c)
	if len(set) == 0 {
		delete(h.clients, c.deviceID)
		return true
	}
	return false
}

func encode(typ string, data any) ([]byte, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Message{Type: typ, Data: raw})
}

// enqueue queues a message without blocking. A client too slow to keep up
// is disconnected; it reconnects and refetches its state.
func (h *Hub) enqueue(c *client, msg []byte) {
	select {
	case c.send <- msg:
	default:
		h.log.Warn("ws client too slow; disconnecting", "device", c.deviceID)
		c.cancel()
	}
}

// Send delivers a message to every connection of the given devices.
func (h *Hub) Send(deviceIDs []string, typ string, data any) {
	msg, err := encode(typ, data)
	if err != nil {
		h.log.Error("encode ws message", "type", typ, "err", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range deviceIDs {
		for c := range h.clients[id] {
			h.enqueue(c, msg)
		}
	}
}

// Broadcast delivers a message to every connection.
func (h *Hub) Broadcast(typ string, data any) {
	msg, err := encode(typ, data)
	if err != nil {
		h.log.Error("encode ws message", "type", typ, "err", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, set := range h.clients {
		for c := range set {
			h.enqueue(c, msg)
		}
	}
}

func (h *Hub) presence(ctx context.Context, role string) ([]byte, bool) {
	if h.Presence == nil {
		return nil, false
	}
	p, err := h.Presence(ctx, role)
	if err != nil {
		h.log.Error("build presence", "err", err)
		return nil, false
	}
	msg, err := encode("presence", p)
	if err != nil {
		h.log.Error("encode presence", "err", err)
		return nil, false
	}
	return msg, true
}

func (h *Hub) sendPresence(ctx context.Context, c *client) {
	if msg, ok := h.presence(ctx, c.role); ok {
		h.mu.Lock()
		h.enqueue(c, msg)
		h.mu.Unlock()
	}
}

// BroadcastPresence sends the current device list to every connection,
// each getting the list its role may see.
func (h *Hub) BroadcastPresence(ctx context.Context) {
	msgs := map[string][]byte{}
	for _, role := range []string{"owner", "guest"} {
		if msg, ok := h.presence(ctx, role); ok {
			msgs[role] = msg
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, set := range h.clients {
		for c := range set {
			if msg := msgs[c.role]; msg != nil {
				h.enqueue(c, msg)
			}
		}
	}
}

// Online returns the ids of devices with at least one open connection.
func (h *Hub) Online() map[string]bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[string]bool, len(h.clients))
	for id := range h.clients {
		out[id] = true
	}
	return out
}

// IsOnline reports whether a device has an open connection.
func (h *Hub) IsOnline(deviceID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients[deviceID]) > 0
}

// Count returns how many devices are connected.
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// Disconnect closes every connection of a device, for example when it is revoked.
func (h *Hub) Disconnect(deviceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients[deviceID] {
		go c.conn.Close(websocket.StatusPolicyViolation, "device revoked")
		c.cancel()
	}
}

// CloseAll closes every connection, for shutdown.
func (h *Hub) CloseAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, set := range h.clients {
		for c := range set {
			go c.conn.Close(websocket.StatusGoingAway, "server shutting down")
			c.cancel()
		}
	}
}
