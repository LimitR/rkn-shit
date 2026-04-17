// Package ui implements the Fyne user interface for rknshit-phone.
package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"rknshit-phone/internal/audio"
	"rknshit-phone/internal/call"
	"rknshit-phone/internal/keys"
)

// Run builds and shows the main application window.
func Run(a fyne.App) {
	// Point key storage at the app's private writable directory.
	// On Android/iOS this is the only location the app can write to.
	// On desktop it falls back to the Fyne preferences path (~/.config/fyne/...).
	dataDir := a.Storage().RootURI().Path()
	keys.InitDataDir(dataDir)

	// Request microphone permission after the app's event loop is running.
	// driver.RunNative requires an active event loop, so we defer the request
	// to the OnStarted lifecycle hook rather than calling it before ShowAndRun.
	a.Lifecycle().SetOnStarted(func() {
		audio.RequestMicrophonePermission()
	})

	w := a.NewWindow("rknshit-phone")
	w.Resize(fyne.NewSize(420, 680))

	tabs := container.NewAppTabs(
		container.NewTabItem("Call", makeHomeScreen(w, func(cfg call.Config) {
			showCallScreen(w, cfg)
		})),
		container.NewTabItem("Messages", makeChatScreen(w, dataDir)),
		container.NewTabItem("Stego", makeStegoScreen(w)),
		container.NewTabItem("Keys", makeKeysScreen(w)),
	)
	tabs.SetTabLocation(container.TabLocationBottom)

	w.SetContent(tabs)
	w.ShowAndRun()
}

// showCallScreen replaces window content with the active call UI.
func showCallScreen(w fyne.Window, cfg call.Config) {
	prev := w.Content()
	callUI := makeCallScreen(w, cfg, func() {
		w.SetContent(prev)
	})

	header := container.NewVBox(
		widget.NewLabel("Active call"),
		widget.NewSeparator(),
	)
	w.SetContent(container.NewBorder(header, nil, nil, nil, callUI))
}

// errorf is a simple fmt.Errorf wrapper used across UI files.
func errorf(msg string) error {
	return fmt.Errorf("%s", msg)
}
