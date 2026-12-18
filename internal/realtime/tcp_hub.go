package realtime

import (
	"bufio"
	"encoding/json"
	"log"
	"net"
	"sync"

	"project-mangahub/internal/auth"
)

// TCPMessage
type TCPMessage struct {
	Type    string `json:"type"`              // "auth", "progress_updated"
	UserID  int    `json:"user_id,omitempty"` //test (JWT)
	Token   string `json:"token,omitempty"`
	MangaID string `json:"manga_id,omitempty"`
	Chapter int    `json:"chapter,omitempty"`
	Version int    `json:"version,omitempty"`
}

type TCPClient struct {
	conn   net.Conn
	userID int
	send   chan []byte
}

type TCPHub struct {
	mu      sync.RWMutex
	clients map[int]map[*TCPClient]bool // userID -> list access TUI
	verify  func(string) (*auth.Claims, error)
}

func NewTCPHub(verify func(string) (*auth.Claims, error)) *TCPHub {
	return &TCPHub{
		clients: make(map[int]map[*TCPClient]bool),
		verify:  verify,
	}
}

// Start TCP (:9090)
func (h *TCPHub) Start(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	log.Printf("TCP Progress Sync Server running on %s", addr)

	for {
		conn, err := ln.Accept()
		if err != nil {
			log.Printf("TCP accept error: %v", err)
			continue
		}
		go h.handleConnection(conn)
	}
}

func (h *TCPHub) handleConnection(conn net.Conn) {
	defer conn.Close()

	reader := bufio.NewReader(conn)

	line, err := reader.ReadBytes('\n')
	if err != nil {
		return
	}

	var authMsg TCPMessage
	if err := json.Unmarshal(line, &authMsg); err != nil || authMsg.Type != "auth" || authMsg.Token == "" {
		log.Println("TCP client failed initial auth: missing token")
		return
	}

	claims, err := h.verify(authMsg.Token)
	if err != nil {
		log.Printf("TCP client failed initial auth: %v", err)
		return
	}

	client := &TCPClient{
		conn:   conn,
		userID: int(claims.UserID),
		send:   make(chan []byte, 64),
	}

	h.register(client)
	defer h.unregister(client)

	// run goroutine data to link TCP
	go client.writeLoop()

	// loop connect and check client out
	for {
		if _, err := reader.ReadBytes('\n'); err != nil {
			break
		}
	}
}

func (h *TCPHub) register(c *TCPClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[c.userID] == nil {
		h.clients[c.userID] = make(map[*TCPClient]bool)
	}
	h.clients[c.userID][c] = true
	log.Printf("TCP registered: user_id=%d", c.userID)
}

func (h *TCPHub) unregister(c *TCPClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if conns, ok := h.clients[c.userID]; ok {
		if _, exists := conns[c]; exists {
			delete(conns, c)
			close(c.send)
			if len(conns) == 0 {
				delete(h.clients, c.userID)
			}
			log.Printf("TCP unregistered: user_id=%d", c.userID)
		}
	}
}

func (c *TCPClient) writeLoop() {
	for msg := range c.send {
		msg = append(msg, '\n')
		if _, err := c.conn.Write(msg); err != nil {
			return
		}
	}
}

func (h *TCPHub) BroadcastProgress(userID int, mangaID string, chapter int, version int) {
	payload, err := json.Marshal(TCPMessage{
		Type:    "progress_updated",
		MangaID: mangaID,
		Chapter: chapter,
		Version: version,
	})
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	conns, ok := h.clients[userID]
	if !ok {
		return
	}

	for client := range conns {
		select {
		case client.send <- payload:
		default:
		}
	}
}
