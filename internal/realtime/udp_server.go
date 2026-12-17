package realtime

import (
	"encoding/json"
	"log"
	"net"
	"sync"
)

// UDPMessage ft JSON
type UDPMessage struct {
	Type    string `json:"type"` // "subscribe", "unsubscribe", "new_chapter"
	MangaID string `json:"manga_id,omitempty"`
	Chapter int    `json:"chapter,omitempty"`
}

type UDPServer struct {
	conn        net.PacketConn
	mu          sync.RWMutex
	subscribers map[string]*net.UDPAddr // key = addr.String()
}

func NewUDPServer() *UDPServer {
	return &UDPServer{
		subscribers: make(map[string]*net.UDPAddr),
	}
}

// Start ( :9091)
func (s *UDPServer) Start(addr string) error {
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return err
	}
	s.conn = conn
	log.Printf("UDP Notification Server running on %s", addr)

	buf := make([]byte, 1024)
	for {
		n, remoteAddr, err := conn.ReadFrom(buf)
		if err != nil {
			log.Printf("UDP read error: %v", err)
			continue
		}

		udpAddr, ok := remoteAddr.(*net.UDPAddr)
		if !ok {
			continue
		}

		var msg UDPMessage
		if err := json.Unmarshal(buf[:n], &msg); err != nil {
			continue
		}

		s.handleMessage(msg, udpAddr)
	}
}

func (s *UDPServer) handleMessage(msg UDPMessage, addr *net.UDPAddr) {
	key := addr.String()

	s.mu.Lock()
	defer s.mu.Unlock()

	switch msg.Type {
	case "subscribe":
		s.subscribers[key] = addr
		log.Printf("UDP subscribed: %s", key)
	case "unsubscribe":
		delete(s.subscribers, key)
		log.Printf("UDP unsubscribed: %s", key)
	}
}

// NotifyNewChapter
func (s *UDPServer) NotifyNewChapter(mangaID string, chapter int) {
	if s.conn == nil {
		return
	}

	payload, err := json.Marshal(UDPMessage{
		Type:    "new_chapter",
		MangaID: mangaID,
		Chapter: chapter,
	})
	if err != nil {
		return
	}

	s.mu.RLock()
	targets := make([]*net.UDPAddr, 0, len(s.subscribers))
	for _, addr := range s.subscribers {
		targets = append(targets, addr)
	}
	s.mu.RUnlock()

	// send best-effort to subscriber; client off then skip
	for _, target := range targets {
		if _, err := s.conn.WriteTo(payload, target); err != nil {
			log.Printf("UDP send error to %s: %v", target.String(), err)
		}
	}
}
