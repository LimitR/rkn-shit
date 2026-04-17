package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rknshit-phone/internal/call"
)

// makeCallScreen builds the active-call UI and launches the call goroutine.
// onEnd is called when the call finishes (user hangs up or remote end).
func makeCallScreen(w fyne.Window, cfg call.Config, onEnd func()) fyne.CanvasObject {
	// ── Status area ───────────────────────────────────────────────────────────
	statusLabel := widget.NewLabel("Connecting…")
	statusLabel.Alignment = fyne.TextAlignCenter
	statusLabel.TextStyle = fyne.TextStyle{Bold: true}

	detailLabel := widget.NewLabel("")
	detailLabel.Alignment = fyne.TextAlignCenter
	detailLabel.Wrapping = fyne.TextWrapBreak

	micStatus := widget.NewLabel("")
	micStatus.Importance = widget.WarningImportance
	micStatus.Alignment = fyne.TextAlignCenter

	spinner := widget.NewProgressBarInfinite()

	// ── Code display (receiver mode) ──────────────────────────────────────────
	codeLabel := widget.NewLabel("")
	codeLabel.Alignment = fyne.TextAlignCenter
	codeLabel.Wrapping = fyne.TextWrapBreak

	copyCodeBtn := widget.NewButtonWithIcon("Copy code", theme.ContentCopyIcon(), func() {
		code := codeLabel.Text
		if code == "" {
			return
		}
		fyne.CurrentApp().Clipboard().SetContent(code)
	})
	copyCodeBtn.Hide()

	codeCard := widget.NewCard("", "Your code", container.NewVBox(codeLabel, copyCodeBtn))
	codeCard.Hide()

	ctx, cancel := context.WithCancel(context.Background())

	var endOnce sync.Once
	finish := func() {
		endOnce.Do(func() {
			cancel()
			fyne.Do(onEnd)
		})
	}

	// Mute toggle — owned by UI, read per-frame by call.Run.
	var muted atomic.Bool
	cfg.Muted = &muted

	// Show a dialog if the mic fails to open (call continues with silence).
	cfg.OnMicError = func(err error) {
		fyne.Do(func() {
			micStatus.SetText("⚠ Микрофон недоступен — отправляется тишина")

			detail := ""
			if err != nil {
				detail = err.Error() + "\n\n"
			}
			detail += "Если проблема в разрешении — откройте:\n" +
				"Настройки → Приложения → rknshit-phone → Разрешения → Микрофон → Разрешить\n\n" +
				"Затем перезапустите приложение и позвоните снова."
			dialog.ShowInformation("Нет доступа к микрофону", detail, w)
		})
	}

	muteBtn := widget.NewButtonWithIcon("Mute", theme.VolumeUpIcon(), nil)
	muteBtn.OnTapped = func() {
		if muted.Load() {
			muted.Store(false)
			muteBtn.SetText("Mute")
			muteBtn.SetIcon(theme.VolumeUpIcon())
			muteBtn.Importance = widget.MediumImportance
		} else {
			muted.Store(true)
			muteBtn.SetText("Unmuted — tap to mute")
			muteBtn.SetIcon(theme.VolumeMuteIcon())
			muteBtn.Importance = widget.WarningImportance
		}
		muteBtn.Refresh()
	}

	hangupBtn := widget.NewButtonWithIcon("  Hang up  ", theme.MediaStopIcon(), func() {
		finish()
	})
	hangupBtn.Importance = widget.DangerImportance

	stateText := map[string]string{
		"connecting":  "Connecting…",
		"waiting":     "Waiting for caller…",
		"handshaking": "Establishing secure channel…",
		"streaming":   "Call in progress",
		"ended":       "Call ended",
		"error":       "Error",
	}

	eventC := make(chan call.Event, 32)

	go func() {
		for ev := range eventC {
			ev := ev
			fyne.Do(func() {
				text, ok := stateText[ev.State]
				if !ok {
					text = ev.State
				}
				statusLabel.SetText(text)

				if ev.State == "error" {
					detailLabel.SetText("Error: " + ev.Msg)
					spinner.Hide()
				} else if ev.Msg != "" {
					detailLabel.SetText(ev.Msg)
				}

				if ev.State == "streaming" {
					spinner.Hide()
					statusLabel.Importance = widget.SuccessImportance
				} else if ev.State != "ended" && ev.State != "error" {
					spinner.Show()
					statusLabel.Importance = widget.MediumImportance
				}

				if ev.Code != "" {
					codeLabel.SetText(ev.Code)
					copyCodeBtn.Show()
					codeCard.Show()
				}

				if ev.State == "ended" || ev.State == "error" {
					spinner.Hide()
					muteBtn.Disable()
					hangupBtn.SetText("Close")
					hangupBtn.Icon = theme.CancelIcon()
					hangupBtn.Importance = widget.MediumImportance
					hangupBtn.OnTapped = func() { finish() }
					hangupBtn.Refresh()
				}
			})
		}
		fyne.Do(func() {
			spinner.Hide()
			muteBtn.Disable()
			hangupBtn.SetText("Close")
			hangupBtn.Icon = theme.CancelIcon()
			hangupBtn.Importance = widget.MediumImportance
			hangupBtn.OnTapped = func() { finish() }
			hangupBtn.Refresh()
		})
	}()

	go func() {
		defer close(eventC)
		if err := call.Run(ctx, cfg, eventC); err != nil && ctx.Err() == nil {
			select {
			case eventC <- call.Event{State: "error", Msg: err.Error()}:
			default:
			}
		}
	}()

	// ── Header info ───────────────────────────────────────────────────────────
	modeText := "Caller"
	if cfg.Mode == call.ModeReceiver {
		modeText = "Receiver"
	}
	transport := "VK"
	if strings.Contains(cfg.Link, "telemost") {
		transport = "Telemost"
	}
	encText := "Plain"
	if len(cfg.SharedKey) == 32 {
		encText = "Encrypted (AES-256)"
	}

	infoLabel := widget.NewLabel(fmt.Sprintf("%s  ·  %s  ·  %s", transport, modeText, encText))
	infoLabel.Alignment = fyne.TextAlignCenter

	encNote := widget.NewLabel("Note: encrypted audio only works between two instances of this app")
	encNote.Importance = widget.LowImportance
	encNote.Alignment = fyne.TextAlignCenter
	encNote.Wrapping = fyne.TextWrapBreak
	if len(cfg.SharedKey) != 32 {
		encNote.Hide()
	}

	statusCard := widget.NewCard("", "", container.NewVBox(
		infoLabel,
		encNote,
		widget.NewSeparator(),
		statusLabel,
		spinner,
		detailLabel,
		micStatus,
	))

	return container.NewVBox(
		statusCard,
		codeCard,
		muteBtn,
		hangupBtn,
	)
}
