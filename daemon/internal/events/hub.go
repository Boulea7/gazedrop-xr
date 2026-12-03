package events

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = 25 * time.Second
	maxMessageSize = 64 * 1024
)

// Hub manages WebSocket clients and in-process subscribers for real-time GazeDrop events.
type Hub struct {
	mu          sync.RWMutex
	clients     map[*wsClient]struct{}
	subscribers map[chan model.WsEvent]struct{}
	snapshotFn  func() any
	upgrader    websocket.Upgrader
}

type wsClient struct {
	conn *websocket.Conn
	send chan []byte
}

// NewHub creates a new event hub.
func NewHub() *Hub {
	return &Hub{
		clients:     make(map[*wsClient]struct{}),
		subscribers: make(map[chan model.WsEvent]struct{}),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				// Access control is enforced on the HTTP handler (loopback and trusted browser origin).
				return true
			},
		},
	}
}

// SetSnapshotProvider configures the payload sent immediately upon WS connect.
func (h *Hub) SetSnapshotProvider(fn func() any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.snapshotFn = fn
}

// Subscribe registers an in-process listener (primarily for tests and CLI bridges).
func (h *Hub) Subscribe() (<-chan model.WsEvent, func()) {
	ch := make(chan model.WsEvent, 64)
	h.mu.Lock()
	h.subscribers[ch] = struct{}{}
	h.mu.Unlock()

	cancel := func() {
		h.mu.Lock()
		if _, ok := h.subscribers[ch]; ok {
			delete(h.subscribers, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
	return ch, cancel
}

// Publish broadcasts an event to all connected WebSocket clients and in-process subscribers.
func (h *Hub) Publish(eventType string, payload any) {
	evt := model.WsEvent{
		Type:      eventType,
		Timestamp: model.NowRFC3339(),
		Payload:   payload,
	}
	raw, err := json.Marshal(evt)
	if err != nil {
		return
	}

	h.mu.RLock()
	clients := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	subs := make([]chan model.WsEvent, 0, len(h.subscribers))
	for ch := range h.subscribers {
		subs = append(subs, ch)
	}
	h.mu.RUnlock()

	for _, c := range clients {
		select {
		case c.send <- raw:
		default:
			// Slow consumer: drop event rather than blocking daemon paths.
		}
	}
	for _, ch := range subs {
		select {
		case ch <- evt:
		default:
		}
	}
}

// ServeWS upgrades an HTTP connection to WebSocket and streams live events.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	client := &wsClient{
		conn: conn,
		send: make(chan []byte, 64),
	}

	h.mu.Lock()
	h.clients[client] = struct{}{}
	snapshotFn := h.snapshotFn
	h.mu.Unlock()

	if snapshotFn != nil {
		snap := model.WsEvent{
			Type:      "snapshot",
			Timestamp: model.NowRFC3339(),
			Payload:   snapshotFn(),
		}
		if raw, err := json.Marshal(snap); err == nil {
			select {
			case client.send <- raw:
			default:
			}
		}
	}

	go h.writePump(client)
	h.readPump(client)
}

func (h *Hub) removeClient(client *wsClient) {
	h.mu.Lock()
	if _, ok := h.clients[client]; ok {
		delete(h.clients, client)
		close(client.send)
	}
	h.mu.Unlock()
}

func (h *Hub) readPump(client *wsClient) {
	defer func() {
		h.removeClient(client)
		_ = client.conn.Close()
	}()
	client.conn.SetReadLimit(maxMessageSize)
	_ = client.conn.SetReadDeadline(time.Now().Add(pongWait))
	client.conn.SetPongHandler(func(string) error {
		_ = client.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, msg, err := client.conn.ReadMessage()
		if err != nil {
			return
		}
		// Allow clients to request a fresh snapshot via {"type":"ping"} or {"type":"snapshot"}.
		var req struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(msg, &req) == nil && req.Type == "snapshot" {
			h.mu.RLock()
			snapshotFn := h.snapshotFn
			h.mu.RUnlock()
			if snapshotFn != nil {
				snap := model.WsEvent{
					Type:      "snapshot",
					Timestamp: model.NowRFC3339(),
					Payload:   snapshotFn(),
				}
				if raw, err := json.Marshal(snap); err == nil {
					select {
					case client.send <- raw:
					default:
					}
				}
			}
		}
	}
}

func (h *Hub) writePump(client *wsClient) {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = client.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-client.send:
			_ = client.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = client.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := client.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = client.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := client.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// ClientCount returns the number of active WebSocket connections.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}
