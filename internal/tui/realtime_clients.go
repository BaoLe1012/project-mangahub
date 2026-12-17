package tui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"

	"github.com/gorilla/websocket"
	"github.com/rivo/tview"
)

// connect WEBSOCKET
func ConnectWebSocket(app *tview.Application, chatView *tview.TextView, room, username string) (*websocket.Conn, error) {
	url := fmt.Sprintf("ws://localhost:8080/ws?room=%s&user=%s", room, username)
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		return nil, err
	}

	// Goroutine listen mess from chat
	go func() {
		defer conn.Close()
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				app.QueueUpdateDraw(func() {
					fmt.Fprintf(chatView, "[red][WS] Disconnected from chat[white]\n")
				})
				return
			}

			var msg struct {
				Type     string `json:"type"`
				Username string `json:"username"`
				Text     string `json:"text"`
			}
			if err := json.Unmarshal(raw, &msg); err != nil {
				continue
			}

			app.QueueUpdateDraw(func() {
				if msg.Type == "system" {
					fmt.Fprintf(chatView, "[gray]* %s[white]\n", msg.Text)
				} else {
					fmt.Fprintf(chatView, "[green]%s:[white] %s\n", msg.Username, msg.Text)
				}
				chatView.ScrollToEnd()
			})
		}
	}()

	return conn, nil
}

// UDP (notice when new one)
func ConnectUDP(app *tview.Application, notifView *tview.TextView) error {
	conn, err := net.Dial("udp", "localhost:9091")
	if err != nil {
		return err
	}

	subPayload := []byte(`{"type":"subscribe"}`)
	if _, err := conn.Write(subPayload); err != nil {
		conn.Close()
		return err
	}

	// Goroutine wait datagram from server
	go func() {
		defer conn.Close()
		buf := make([]byte, 1024)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}

			var alert struct {
				Type    string `json:"type"`
				MangaID string `json:"manga_id"`
				Chapter int    `json:"chapter"`
			}
			if err := json.Unmarshal(buf[:n], &alert); err != nil {
				continue
			}

			if alert.Type == "new_chapter" {
				app.QueueUpdateDraw(func() {
					fmt.Fprintf(notifView, "[yellow]NEW![white] %s - Chapter %d released!\n", alert.MangaID, alert.Chapter)
					notifView.ScrollToEnd()
				})
			}
		}
	}()

	return nil
}

// TCP
func ConnectTCP(app *tview.Application, libraryView *tview.TextView, userID int) error {
	conn, err := net.Dial("tcp", "localhost:9090")
	if err != nil {
		return err
	}

	authMsg := fmt.Sprintf(`{"type":"auth","user_id":%d}`+"\n", userID)
	if _, err := conn.Write([]byte(authMsg)); err != nil {
		conn.Close()
		return err
	}

	go func() {
		defer conn.Close()
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				app.QueueUpdateDraw(func() {
					fmt.Fprintf(libraryView, "\n[red][TCP] Sync disconnected[white]")
				})
				return
			}

			var evt struct {
				Type    string `json:"type"`
				MangaID string `json:"manga_id"`
				Chapter int    `json:"chapter"`
				Version int    `json:"version"`
			}
			if err := json.Unmarshal(line, &evt); err != nil {
				continue
			}

			if evt.Type == "progress_updated" {
				app.QueueUpdateDraw(func() {
					fmt.Fprintf(libraryView, "\n[cyan][Sync][white] %s -> Chapter %d (v%d)", evt.MangaID, evt.Chapter, evt.Version)
				})
			}
		}
	}()

	return nil
}
