package main

import (
	"fmt"

	"github.com/rivo/tview"
)

func main() {
	app := tview.NewApplication()
	pages := tview.NewPages()

	var username, password string
	var exitMessage string

	form := tview.NewForm().
		AddInputField("Username", "", 20, nil, func(text string) {
			username = text
		}).
		AddPasswordField("Password", "", 20, '*', func(text string) {
			password = text
		}).
		AddButton("Login", func() {
			exitMessage = fmt.Sprintf("Submitted: User: %s, Pass: %s", username, password)
			app.Stop()
		}).
		AddButton("Quit", func() {
			exitMessage = "User choose quit"
			app.Stop()
		}).
		SetCancelFunc(func() {
			exitMessage = "Form entry was canceled"
			app.Stop()
		})
	form.SetBorder(true).SetTitle("LOGIN MENU").SetTitleAlign(tview.AlignCenter)

	pages.AddPage("login", form, true, true)
	if err := app.SetRoot(form, true).EnableMouse(true).EnablePaste(true).Run(); err != nil {
		panic(err)
	}

	if exitMessage != "" {
		fmt.Println(exitMessage)
	}
}
