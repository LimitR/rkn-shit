// Package ui implements the Fyne user interface for rknshit-phone.
package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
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
	initLang(a.Preferences())

	// Request microphone permission after the app's event loop is running.
	// driver.RunNative requires an active event loop, so we defer the request
	// to the OnStarted lifecycle hook rather than calling it before ShowAndRun.
	a.Lifecycle().SetOnStarted(func() {
		audio.RequestMicrophonePermission()
	})

	w := a.NewWindow("rknshit-phone")
	w.Resize(fyne.NewSize(420, 820))

	// buildUI reconstructs all tab content — called once at start and again on language switch.
	var buildUI func()
	buildUI = func() {
		tabs := container.NewAppTabs(
			container.NewTabItemWithIcon(T("tab.call"), theme.MediaPlayIcon(),
				makeHomeScreen(w, func(cfg call.Config) { showCallScreen(w, cfg, buildUI) })),
			container.NewTabItemWithIcon(T("tab.messages"), theme.MailComposeIcon(),
				makeChatScreen(w, dataDir)),
			container.NewTabItemWithIcon(T("tab.stego"), theme.FileImageIcon(),
				makeStegoScreen(w)),
			container.NewTabItemWithIcon(T("tab.keys"), theme.StorageIcon(),
				makeKeysScreen(w, a.Preferences(), buildUI)),
		)
		tabs.SetTabLocation(container.TabLocationBottom)
		w.SetContent(tabs)
	}
	buildUI()

	w.ShowAndRun()
}

// showCallScreen replaces window content with the active call UI.
// rebuild is called to restore the main tabs after the call ends.
func showCallScreen(w fyne.Window, cfg call.Config, rebuild func()) {
	callUI := makeCallScreen(w, cfg, rebuild)

	header := container.NewVBox(
		widget.NewLabel(T("app.active_call")),
		widget.NewSeparator(),
	)
	w.SetContent(container.NewBorder(header, nil, nil, nil, callUI))
}

// errorf is a simple fmt.Errorf wrapper used across UI files.
func errorf(msg string) error {
	return fmt.Errorf("%s", msg)
}
