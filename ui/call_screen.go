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
	statusLabel := widget.NewLabel(T("call.connecting"))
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

	copyCodeBtn := widget.NewButtonWithIcon(T("call.copy_code"), theme.ContentCopyIcon(), func() {
		code := codeLabel.Text
		if code == "" {
			return
		}
		fyne.CurrentApp().Clipboard().SetContent(code)
	})
	copyCodeBtn.Hide()

	codeCard := widget.NewCard("", T("call.your_code"), container.NewVBox(codeLabel, copyCodeBtn))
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

	cfg.OnMicError = func(err error) {
		fyne.Do(func() {
			micStatus.SetText(T("call.mic_unavail"))
			detail := ""
			if err != nil {
				detail = err.Error() + "\n\n"
			}
			detail += T("call.mic_err_msg")
			dialog.ShowInformation(T("call.mic_err_title"), detail, w)
		})
	}

	muteBtn := widget.NewButtonWithIcon(T("call.mute"), theme.VolumeUpIcon(), nil)
	muteBtn.OnTapped = func() {
		if muted.Load() {
			muted.Store(false)
			muteBtn.SetText(T("call.mute"))
			muteBtn.SetIcon(theme.VolumeUpIcon())
			muteBtn.Importance = widget.MediumImportance
		} else {
			muted.Store(true)
			muteBtn.SetText(T("call.unmute"))
			muteBtn.SetIcon(theme.VolumeMuteIcon())
			muteBtn.Importance = widget.WarningImportance
		}
		muteBtn.Refresh()
	}

	hangupBtn := widget.NewButtonWithIcon(T("call.hangup"), theme.MediaStopIcon(), func() {
		finish()
	})
	hangupBtn.Importance = widget.DangerImportance

	stateText := map[string]string{
		"connecting":  T("call.connecting"),
		"waiting":     T("call.waiting"),
		"handshaking": T("call.handshaking"),
		"streaming":   T("call.streaming"),
		"ended":       T("call.ended"),
		"error":       T("call.error"),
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
					detailLabel.SetText(T("call.error") + ": " + ev.Msg)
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
					hangupBtn.SetText(T("call.close"))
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
			hangupBtn.SetText(T("call.close"))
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
	modeText := T("call.caller")
	if cfg.Mode == call.ModeReceiver {
		modeText = T("call.receiver")
	}
	transport := "VK"
	if strings.Contains(cfg.Link, "telemost") {
		transport = "Telemost"
	}
	encText := T("call.plain")
	if len(cfg.SharedKey) == 32 {
		encText = T("call.encrypted")
	}

	infoLabel := widget.NewLabel(fmt.Sprintf("%s  ·  %s  ·  %s", transport, modeText, encText))
	infoLabel.Alignment = fyne.TextAlignCenter

	encNote := widget.NewLabel(T("call.enc_note"))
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

	return container.NewBorder(
		container.NewVBox(statusCard, codeCard),
		container.NewVBox(
			container.NewPadded(muteBtn),
			container.NewPadded(hangupBtn),
		),
		nil, nil, nil,
	)
}
