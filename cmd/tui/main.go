package main

import (
	"encoding/json"
	"fmt"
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
	chatView        *tview.TextView
	notifView       *tview.TextView
	librarySync     *tview.TextView
	realtimeStarted bool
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
	for _, name := range []string{"search", "results", "details", "library", "chat", "notifications"} {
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
				if conn, err := tui.ConnectWebSocket(u.app, u.chatView, "general", u.username); err == nil {
					u.wsConn = conn
				} else {
					fmt.Fprintf(u.chatView, "[red][WS] Failed: %v[white]\n", err)
				}
				if err := tui.ConnectUDP(u.app, u.notifView); err != nil {
					fmt.Fprintf(u.notifView, "[red][UDP] Failed: %v[white]\n", err)
				}
				if err := tui.ConnectTCP(u.app, u.librarySync, int(session.User.ID)); err != nil {
					fmt.Fprintf(u.librarySync, "[red][TCP] Failed: %v[white]\n", err)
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
	input := tview.NewInputField().SetLabel("Chat > ").SetFieldWidth(0)
	input.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			msg := input.GetText()
			if msg != "" && u.wsConn != nil {
				payload, _ := json.Marshal(map[string]string{
					"type": "chat",
					"room": "general",
					"text": msg,
				})
				if err := u.wsConn.WriteMessage(websocket.TextMessage, payload); err != nil {
					fmt.Fprintf(u.chatView, "[red][WS] Send error: %v[white]\n", err)
				}
				input.SetText("")
			}
		case tcell.KeyEsc:
			u.search()
		}
	})

	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(u.chatView, 0, 1, false).
		AddItem(input, 1, 0, true)

	u.show("chat", layout, "Enter: send message   Esc: back to menu")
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
