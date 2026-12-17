package main

import (
	"encoding/json"
	"fmt"

	"project-mangahub/internal/tui"

	"github.com/gdamore/tcell/v2"
	"github.com/gorilla/websocket"
	"github.com/rivo/tview"
)

func main() {
	app := tview.NewApplication()
	pages := tview.NewPages()

	var username, password string
	var wsConn *websocket.Conn

	//main ui
	header := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter).
		SetText("[yellow]MangaHub TUI[white] | [F1] Search | [F2] Library | [F3] Chat | [F4] Notifications | [Esc] Quit")

	searchList := tview.NewList().
		AddItem("One Piece", "Ch. 1120 - Adventure, Action", '1', nil).
		AddItem("Jujutsu Kaisen", "Ch. 271 - Supernatural, Action", '2', nil)
	searchList.SetBorder(true).SetTitle(" Manga Browser (Search) ")

	libraryView := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetText("My Library:\n- One Piece [green](Reading: Ch. 25)[white]\n")
	libraryView.SetBorder(true).SetTitle(" My Library (TCP Sync) ")

	chatView := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetText("[cyan][general][white] Connecting to chat...\n")
	chatView.SetBorder(true).SetTitle(" Discussion (WebSocket) ")

	chatInput := tview.NewInputField().
		SetLabel("Chat > ").
		SetFieldWidth(0)

	//send mess when Enter
	chatInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter {
			msg := chatInput.GetText()
			if msg != "" && wsConn != nil {
				payload, _ := json.Marshal(map[string]string{
					"type": "chat",
					"room": "general",
					"text": msg,
				})
				if err := wsConn.WriteMessage(websocket.TextMessage, payload); err != nil {
					fmt.Fprintf(chatView, "[red][WS] Send error: %v[white]\n", err)
				}
				chatInput.SetText("")
			}
		}
	})

	chatPanel := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(chatView, 0, 1, false).
		AddItem(chatInput, 1, 0, true)

	notifView := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetText("[gray]Waiting for UDP new-chapter alerts...\n")
	notifView.SetBorder(true).SetTitle(" Notifications (UDP) ")

	leftCol := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(searchList, 0, 1, true).
		AddItem(libraryView, 0, 1, false)

	rightCol := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(chatPanel, 0, 2, false).
		AddItem(notifView, 0, 1, false)

	body := tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(leftCol, 0, 1, true).
		AddItem(rightCol, 0, 1, false)

	mainLayout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(header, 1, 0, false).
		AddItem(body, 0, 1, true)

	//UPDATE: Login page
	statusText := tview.NewTextView().
		SetDynamicColors(true).
		SetTextAlign(tview.AlignCenter).
		SetText("[yellow]Enter any username/password to connect")

	loginForm := tview.NewForm().
		AddInputField("Username", "", 20, nil, func(text string) {
			username = text
		}).
		AddPasswordField("Password", "", 20, '*', func(text string) {
			password = text
		}).
		AddButton("Login", func() {
			if username == "" {
				statusText.SetText("[red]Username cannot be empty!")
				return
			}
			_ = password // call HTTP Login take JWT

			// connect 3 channel real-time
			var err error
			wsConn, err = tui.ConnectWebSocket(app, chatView, "general", username)
			if err != nil {
				fmt.Fprintf(chatView, "[red][WS] Failed: %v[white]\n", err)
			}
			if err := tui.ConnectUDP(app, notifView); err != nil {
				fmt.Fprintf(notifView, "[red][UDP] Failed: %v[white]\n", err)
			}
			if err := tui.ConnectTCP(app, libraryView, 1); err != nil {
				fmt.Fprintf(libraryView, "\n[red][TCP] Failed: %v[white]", err)
			}

			pages.SwitchToPage("main")
		}).
		AddButton("Quit", func() {
			app.Stop()
		})
	loginForm.SetBorder(true).SetTitle(" LOGIN MENU ").SetTitleAlign(tview.AlignCenter)

	loginLayout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(loginForm, 11, 1, true).
		AddItem(statusText, 2, 1, false).
		AddItem(nil, 0, 1, false)

	app.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		front, _ := pages.GetFrontPage()
		if front != "main" {
			return event
		}
		switch event.Key() {
		case tcell.KeyF1:
			app.SetFocus(searchList)
			return nil
		case tcell.KeyF2:
			app.SetFocus(libraryView)
			return nil
		case tcell.KeyF3:
			app.SetFocus(chatInput)
			return nil
		case tcell.KeyF4:
			app.SetFocus(notifView)
			return nil
		case tcell.KeyEsc:
			app.Stop()
			return nil
		}
		return event
	})

	pages.AddPage("login", loginLayout, true, true)
	pages.AddPage("main", mainLayout, true, false)

	if err := app.SetRoot(pages, true).EnableMouse(true).EnablePaste(true).Run(); err != nil {
		panic(err)
	}
}
