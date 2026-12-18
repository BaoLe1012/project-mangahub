package realtime

import (
	"encoding/json"
	"log"
	"net/http"
	"time"

	"project-mangahub/internal/auth"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = (pongWait * 9) / 10
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true // access for TUI / local client
	},
}

// ChatMessage /w JSON
type ChatMessage struct {
	Type     string `json:"type"`
	Room     string `json:"room"`               // "general"
	Username string `json:"username,omitempty"` // Alice,Bob
	Text     string `json:"text"`
}

type Client struct {
	hub      *WSHub
	conn     *websocket.Conn
	send     chan []byte
	room     string
	username string
}

type roomBroadcast struct {
	room    string
	payload []byte
}

// WSHub manage room
type WSHub struct {
	// rooms[name of room][client] = true
	rooms      map[string]map[*Client]bool
	register   chan *Client
	unregister chan *Client
	broadcast  chan roomBroadcast
	verify     func(string) (*auth.Claims, error)
}

func NewWSHub(verify func(string) (*auth.Claims, error)) *WSHub {
	return &WSHub{
		rooms:      make(map[string]map[*Client]bool),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		broadcast:  make(chan roomBroadcast, 256),
		verify:     verify,
	}
}

// Run 1 goroutine avoid race condition
func (h *WSHub) Run() {
	for {
		select {
		case client := <-h.register:
			if h.rooms[client.room] == nil {
				h.rooms[client.room] = make(map[*Client]bool)
			}
			h.rooms[client.room][client] = true

			// Note room when new one join
			joinMsg, _ := json.Marshal(ChatMessage{
				Type: "system",
				Room: client.room,
				Text: client.username + " joined the room",
			})
			h.sendToRoom(client.room, joinMsg)

		case client := <-h.unregister:
			if clients, ok := h.rooms[client.room]; ok {
				if _, exists := clients[client]; exists {
					delete(clients, client)
					close(client.send)
					if len(clients) == 0 {
						delete(h.rooms, client.room)
					}

					leaveMsg, _ := json.Marshal(ChatMessage{
						Type: "system",
						Room: client.room,
						Text: client.username + " left the room",
					})
					h.sendToRoom(client.room, leaveMsg)
				}
			}

		case msg := <-h.broadcast:
			h.sendToRoom(msg.room, msg.payload)
		}
	}
}

func (h *WSHub) sendToRoom(room string, payload []byte) {
	clients, ok := h.rooms[room]
	if !ok {
		return
	}
	for client := range clients {
		select {
		case client.send <- payload:
		default:
			// Client lag then kickoff
			close(client.send)
			delete(clients, client)
		}
	}
}

// HandleWebSocket link route GET /ws
func (h *WSHub) HandleWebSocket(c *gin.Context) {
	// get room and name to query param
	room := c.DefaultQuery("room", "general")
	token := c.Query("token")
	if token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing token"})
		return
	}
	claims, err := h.verify(token)
	if err != nil {
		log.Println("ws upgrade error:", err)
		return
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Println("ws upgrade error:", err)
		return
	}

	client := &Client{
		hub:      h,
		conn:     conn,
		send:     make(chan []byte, 256),
		room:     room,
		username: claims.Username,
	}

	h.register <- client

	go client.writePump()
	go client.readPump()
}

func (c *Client) readPump() {
	defer func() {
		c.hub.unregister <- c
		c.conn.Close()
	}()

	c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			break
		}

		// server-side room & username
		var incoming ChatMessage
		if err := json.Unmarshal(raw, &incoming); err != nil {
			continue
		}
		incoming.Type = "chat"
		incoming.Room = c.room
		incoming.Username = c.username

		data, err := json.Marshal(incoming)
		if err != nil {
			continue
		}

		c.hub.broadcast <- roomBroadcast{
			room:    c.room,
			payload: data,
		}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}

		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
