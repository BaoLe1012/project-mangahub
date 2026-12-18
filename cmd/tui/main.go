package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"project-mangahub/internal/tui"
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/gorilla/websocket"
	"github.com/rivo/tview"
)

type ui struct {
	app             *tview.Application
	pages           *tview.Pages
	message         *tview.TextView
	api             client
	busy            bool
	username        string
	wsConn          *websocket.Conn
	tcpConn         net.Conn
	chatView        *tview.TextView
	notifView       *tview.TextView
	librarySync     *tview.TextView
	realtimeStarted bool
	room            string
}

func main() {
	base := os.Getenv("HTTP_ADDR")
	if base == "" {
		base = "127.0.0.1:8080"
	}
	u := &ui{app: tview.NewApplication(), pages: tview.NewPages(), message: tview.NewTextView(), api: client{base: "http://" + base + "/api"}}

	//cre chatView-noti-libl
	u.chatView = tview.NewTextView().SetDynamicColors(true).SetScrollable(true)
	u.chatView.SetBorder(true).SetTitle(" Discussion (WebSocket) ")

	u.notifView = tview.NewTextView().SetDynamicColors(true).SetScrollable(true)
	u.notifView.SetBorder(true).SetTitle(" Notifications (UDP) ")

	u.librarySync = tview.NewTextView().SetDynamicColors(true).SetScrollable(true)
	u.librarySync.SetBorder(true).SetTitle(" Live Sync Log (TCP) ")

	root := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(u.pages, 0, 1, true).AddItem(u.message, 2, 0, false)
	u.login()
	if err := u.app.SetRoot(root, true).EnableMouse(true).EnablePaste(true).Run(); err != nil {
		panic(err)
	}
}

func (u *ui) show(name string, view tview.Primitive, hint string) {
	u.pages.AddAndSwitchToPage(name, view, true)
	u.app.SetFocus(view)
	u.message.SetText(hint)
}

// Only the UI loop touches widgets. While a request runs, navigation is locked.
func (u *ui) run(work func() error, done func()) {
	if u.busy {
		return
	}
	u.busy = true
	u.message.SetText("Loading...")
	go func() {
		err := work()
		u.app.QueueUpdateDraw(func() {
			u.busy = false
			if err != nil {
				u.message.SetText(err.Error())
				return
			}
			done()
		})
	}()
}

func (u *ui) login() {
	if u.busy {
		return
	}
	u.api.token = ""
	if u.wsConn != nil {
		u.wsConn.Close()
		u.wsConn = nil
	}
	if u.tcpConn != nil {
		u.tcpConn.Close()
		u.tcpConn = nil
	}
	u.room = ""
	for _, name := range []string{"search", "results", "details", "library", "chat", "chat_rooms", "notifications", "status_help"} {
		u.pages.RemovePage(name)
	}
	var username, password string
	form := tview.NewForm()
	submit := func(register bool) {
		input := map[string]string{"username": strings.TrimSpace(username), "password": password}
		var session struct {
			Token string `json:"token"`
			User  struct {
				ID       int64  `json:"id"`
				Username string `json:"username"`
			} `json:"user"`
		}

		u.run(func() error {
			if register {
				if err := u.api.request("POST", "/auth/register", input, nil); err != nil {
					return err
				}
			}
			return u.api.request("POST", "/auth/login", input, &session)
		}, func() {
			u.api.token = session.Token
			u.username = session.User.Username
			if u.username == "" {
				u.username = strings.TrimSpace(username)
			}
			form.GetFormItem(1).(*tview.InputField).SetText("")
			if !u.realtimeStarted {
				u.realtimeStarted = true
				u.room = "general"
				if conn, err := tui.ConnectWebSocket(u.app, u.chatView, "general", u.api.token); err == nil {
					u.wsConn = conn
				} else {
					fmt.Fprintf(u.chatView, "[red][WS] Failed: %v[white]\n", err)
				}
				if conn, err := tui.ConnectTCP(u.app, u.librarySync, u.api.token, func() {
					page, _ := u.pages.GetFrontPage()
					if page == "library" {
						u.library()
					}
				}); err == nil {
					u.tcpConn = conn
				} else {
					fmt.Fprintf(u.librarySync, "[red][TCP] Failed: %v[white]\n", err)
				}
				if !u.realtimeStarted {
					u.realtimeStarted = true
					if err := tui.ConnectUDP(u.app, u.notifView); err != nil {
						fmt.Fprintf(u.notifView, "[red][UDP] Failed: %v[white]\n", err)
					}
				}
			}
			u.search()
		})
	}
	form.AddInputField("Username", "", 24, nil, func(s string) { username = s }).
		AddPasswordField("Password", "", 24, '*', func(s string) { password = s }).
		AddButton("Login", func() { submit(false) }).
		AddButton("Register", func() { submit(true) }).
		AddButton("Quit", u.app.Stop).SetCancelFunc(u.app.Stop)
	form.SetBorder(true).SetTitle(" MangaHub | Login ")
	u.show("login", form, "Tab: next field   Enter: select   Register: create account and sign in (password 8-72 bytes)")
}
func (u *ui) search() {
	if u.busy {
		return
	}
	query := ""
	form := tview.NewForm()
	form.AddInputField("Title", "", 28, nil, func(s string) { query = s }).
		AddButton("Search", func() { u.results(query) }).
		AddButton("My Library", u.library).
		AddButton("Chat (WS)", u.chat).
		AddButton("Notifications (UDP)", u.notifications).
		AddButton("Status / Help", u.statusHelp).
		AddButton("Log out", u.login).
		AddButton("Quit", u.app.Stop)
	form.SetBorder(true).SetTitle(" MangaHub | Manga Browser ")
	u.show("search", form, "Leave Title empty to browse all manga. Tab to Search and press Enter.")
}
func (u *ui) results(q string) {
	var data struct{ Items []manga }
	u.run(func() error { return u.api.request("GET", "/manga?q="+url.QueryEscape(q), nil, &data) }, func() {
		list := tview.NewList().SetDoneFunc(u.search)
		list.SetBorder(true).SetTitle(" Search results ")
		for _, book := range data.Items {
			list.AddItem(book.Title, book.Author, 0, func() { u.details(book.ID, nil) })
		}
		list.AddItem("Back", "", 0, u.search)
		hint := "Enter: details   Esc: back"
		if len(data.Items) == 0 {
			hint = "No results. Press Esc to search again."
		}
		u.show("results", list, hint)
	})
}
func (u *ui) library() {
	var data struct{ Items []entry }
	u.run(func() error { return u.api.request("GET", "/library", nil, &data) }, func() {
		list := tview.NewList().SetDoneFunc(u.search)
		list.SetBorder(true).SetTitle(" My Library ")
		for _, item := range data.Items {
			list.AddItem(item.ID, fmt.Sprintf("Chapter %d | %s | v%d", item.Chapter, item.Status, item.Version), 0, func() { u.details(item.ID, &item) })
		}
		list.AddItem("Back", "", 0, u.search)
		u.show("library", list, "Enter: edit progress   Esc: back")
	})
}
func (u *ui) details(id string, item *entry) {
	var book manga
	u.run(func() error { return u.api.request("GET", "/manga/"+url.PathEscape(id), nil, &book) }, func() {
		form := tview.NewForm()
		form.SetBorder(true).SetTitle(" " + book.Title + " ")
		form.AddTextView("Author", book.Author, 0, 1, false, false).
			AddTextView("Genres", strings.Join(book.Genres, ", "), 0, 1, false, false).
			AddTextView("Status", fmt.Sprintf("%s | %d chapters", book.Status, book.Total), 0, 1, false, false).
			AddTextView("About", book.Description, 0, 2, false, false)
		back := u.search
		if item == nil {
			form.AddButton("Add to Library", func() {
				u.run(func() error { return u.api.request("POST", "/library", map[string]string{"manga_id": id}, nil) }, u.library)
			}).AddButton("My Library", u.library)
		} else {
			back = u.library
			chapter := strconv.Itoa(item.Chapter)
			state := item.Status
			states := []string{"plan-to-read", "reading", "completed"}
			index := 0
			for i, s := range states {
				if s == state {
					index = i
				}
			}
			form.AddInputField("Chapter", chapter, 10, tview.InputFieldInteger, func(s string) { chapter = s }).
				AddDropDown("Reading status", states, index, func(s string, _ int) { state = s }).
				AddButton("Save", func() {
					n, err := strconv.Atoi(chapter)
					if err != nil || n < 0 || n > book.Total {
						u.message.SetText(fmt.Sprintf("Enter a chapter from 0 to %d.", book.Total))
						return
					}
					body := map[string]any{"current_chapter": n, "status": state}
					u.run(func() error { return u.api.request("PUT", "/library/"+url.PathEscape(id)+"/progress", body, nil) }, u.library)
				})
		}
		form.AddButton("Back", back).SetCancelFunc(back)
		form.SetItemPadding(0)
		u.show("details", form, "Tab: next control   Enter: select   Esc: back")
	})
}

func (u *ui) chat() {
	if u.busy {
		return
	}
	rooms := []string{"general", "room-1", "room-2"}
	list := tview.NewList().SetDoneFunc(u.search)
	list.SetBorder(true).SetTitle(" Chat Rooms (WebSocket) ")

	for _, r := range rooms {
		roomName := r
		list.AddItem(roomName, "Join discussion room: "+roomName, 0, func() {
			u.room = roomName
			if u.wsConn != nil {
				u.wsConn.Close()
				u.wsConn = nil
			}
			u.chatView.Clear()
			if conn, err := tui.ConnectWebSocket(u.app, u.chatView, u.room, u.api.token); err == nil {
				u.wsConn = conn
				fmt.Fprintf(u.chatView, "[green][WS] Joined room: %s[white]\n", u.room)
			} else {
				fmt.Fprintf(u.chatView, "[red][WS] Failed: %v[white]\n", err)
			}
			u.chatRoom()
		})
	}
	list.AddItem("Back", "Return to main menu", 0, u.search)
	u.show("chat_rooms", list, "Enter: join room   Esc: back to menu")
}

func (u *ui) chatRoom() {
	if u.busy {
		return
	}
	u.chatView.SetTitle(" Discussion | Room: " + u.room + " (WebSocket) ")
	msgInput := tview.NewInputField().SetLabel("[" + u.room + "] Chat > ").SetFieldWidth(0)
	msgInput.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			msg := msgInput.GetText()
			if msg != "" && u.wsConn != nil {
				payload, _ := json.Marshal(map[string]string{
					"type": "chat",
					"room": u.room,
					"text": msg,
				})
				if err := u.wsConn.WriteMessage(websocket.TextMessage, payload); err != nil {
					fmt.Fprintf(u.chatView, "[red][WS] Send error: %v[white]\n", err)
				}
				msgInput.SetText("")
			}
		case tcell.KeyEsc:
			u.chat()
		}
	})

	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(u.chatView, 0, 1, false).
		AddItem(msgInput, 1, 0, true)
	layout.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEsc {
			u.chat()
			return nil
		}
		return event
	})
	u.show("chat", layout, "Enter: send message   Esc: switch room")
}

func (u *ui) notifications() {
	if u.busy {
		return
	}
	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(u.notifView, 0, 1, true).
		AddItem(u.librarySync, 0, 1, false)

	layout.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEsc {
			u.search()
			return nil
		}
		return event
	})

	u.show("notifications", layout, "Shows UDP chapter alerts & TCP sync logs   Esc: back to menu")
}

func (u *ui) statusHelp() {
	if u.busy {
		return
	}

	wsStatus := "[red]Disconnected[white]"
	if u.wsConn != nil {
		wsStatus = "[green]Connected[white] (room: " + u.room + ")"
	}
	rtStatus := "[red]Not started[white]"
	if u.realtimeStarted {
		rtStatus = "[green]Active[white]"
	}
	user := u.username
	if user == "" {
		user = "(not logged in)"
	}

	text := fmt.Sprintf(`[yellow::b]Connection Status[-:-:-]
  User:           %s
  HTTP Backend:   %s
  WebSocket (WS): %s
  TCP / UDP:      %s

[yellow::b]Keyboard Shortcuts[-:-:-]
  Enter           Select / Confirm / Send chat
  Tab             Move focus between fields & buttons
  Esc             Go back to previous menu
  Ctrl + C        Quit application

[yellow::b]Protocols in MangaHub[-:-:-]
  HTTP + JWT      Auth, Search, Library, Progress save
  TCP             Real-time progress sync (same user)
  UDP             Best-effort new chapter notifications
  WebSocket       Live chat with room isolation
  gRPC            Backend <-> Manga Catalog Service`,
		user, u.api.base, wsStatus, rtStatus)

	view := tview.NewTextView().
		SetDynamicColors(true).
		SetText(text).
		SetScrollable(true)
	view.SetBorder(true).SetTitle(" Connection Status & Help ")
	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEsc || event.Key() == tcell.KeyEnter {
			u.search()
			return nil
		}
		return event
	})

	u.show("status_help", view, "Esc / Enter: back to menu")
}
