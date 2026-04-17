package ui

import (
	"fmt"
	"image/color"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rknshit-phone/internal/chat"
	"rknshit-phone/internal/keys"
)

// chatStore is a package-level singleton so the screen can be rebuilt without
// reopening the DB on every tab switch.
var chatStore *chat.Store

func initChatStore(dataDir string) {
	if chatStore != nil {
		return
	}
	var err error
	chatStore, err = chat.Open(dataDir)
	if err != nil {
		log.Printf("chat: failed to open store: %v", err)
	}
}

// ── Tappable container ────────────────────────────────────────────────────────

// tappableStack wraps any CanvasObject and fires onTap when the user taps it.
type tappableStack struct {
	widget.BaseWidget
	inner fyne.CanvasObject
	onTap func()
}

func newTappableStack(inner fyne.CanvasObject, onTap func()) *tappableStack {
	t := &tappableStack{inner: inner, onTap: onTap}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tappableStack) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(t.inner)
}

func (t *tappableStack) Tapped(_ *fyne.PointEvent) {
	if t.onTap != nil {
		t.onTap()
	}
}

func (t *tappableStack) TappedSecondary(_ *fyne.PointEvent) {}

// ── Message bubbles ───────────────────────────────────────────────────────────

func makeBubble(m chat.Message, w fyne.Window) fyne.CanvasObject {
	sent := m.Direction == chat.Sent

	var contentWidget fyne.CanvasObject
	var onTap func()

	if m.Kind == chat.KindImage {
		contentWidget = makeImageWidget(m)
		if m.MediaPath != "" {
			onTap = func() {
				img := canvas.NewImageFromFile(m.MediaPath)
				img.FillMode = canvas.ImageFillContain
				img.SetMinSize(fyne.NewSize(360, 360))
				dialog.ShowCustom("Image", "Close", img, w)
			}
		}
	} else {
		lbl := widget.NewLabel(m.Plaintext)
		lbl.Wrapping = fyne.TextWrapBreak
		if sent {
			lbl.Alignment = fyne.TextAlignTrailing
		}
		contentWidget = lbl
		onTap = func() {
			fyne.CurrentApp().Clipboard().SetContent(m.Plaintext)
		}
	}

	ts := widget.NewLabel(m.Timestamp.Format("15:04"))
	ts.TextStyle = fyne.TextStyle{Italic: true}
	ts.Importance = widget.LowImportance
	if sent {
		ts.Alignment = fyne.TextAlignTrailing
	}

	var bg color.NRGBA
	if sent {
		bg = color.NRGBA{R: 30, G: 100, B: 210, A: 210}
	} else {
		bg = color.NRGBA{R: 55, G: 55, B: 65, A: 200}
	}

	inner := container.NewPadded(container.NewVBox(contentWidget, ts))
	rect := canvas.NewRectangle(bg)
	rect.CornerRadius = 8
	bubble := container.NewStack(rect, inner)

	return newTappableStack(bubble, onTap)
}

// makeImageWidget renders the image inline or a placeholder if the file is gone.
func makeImageWidget(m chat.Message) fyne.CanvasObject {
	if m.MediaPath == "" {
		l := widget.NewLabel("📎 Image (unavailable)")
		l.Importance = widget.LowImportance
		return l
	}
	img := canvas.NewImageFromFile(m.MediaPath)
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSize(220, 165))
	return img
}

// ── Main screen ───────────────────────────────────────────────────────────────

func makeChatScreen(w fyne.Window, dataDir string) fyne.CanvasObject {
	initChatStore(dataDir)

	// ── Contact selector ──────────────────────────────────────────────────────
	contactSelect := widget.NewSelect([]string{}, nil)
	contactSelect.PlaceHolder = "Select contact…"

	var messages []chat.Message
	msgBox := container.NewVBox()
	msgScroll := container.NewVScroll(msgBox)

	rebuildMessages := func() {
		msgBox.Objects = nil
		for _, m := range messages {
			msgBox.Add(makeBubble(m, w))
		}
		msgBox.Refresh()
		msgScroll.ScrollToBottom()
	}

	loadMessages := func(contact string) {
		if chatStore == nil || contact == "" {
			return
		}
		msgs, err := chatStore.Load(contact)
		if err != nil {
			log.Printf("chat: load: %v", err)
			return
		}
		messages = msgs
		rebuildMessages()
	}

	refreshContacts := func() {
		nameSet := map[string]struct{}{}
		if x, err := keys.LoadX25519Contacts(); err == nil {
			for n := range x {
				nameSet[n] = struct{}{}
			}
		}
		if r, err := keys.LoadContacts(); err == nil {
			for n := range r {
				nameSet[n] = struct{}{}
			}
		}
		names := make([]string, 0, len(nameSet))
		for n := range nameSet {
			names = append(names, n)
		}
		sort.Strings(names)
		contactSelect.Options = names
		if len(names) > 0 && contactSelect.Selected == "" {
			contactSelect.SetSelected(names[0])
			loadMessages(names[0])
		}
		contactSelect.Refresh()
	}
	refreshContacts()

	contactSelect.OnChanged = func(name string) {
		loadMessages(name)
	}

	// ── Delete history ────────────────────────────────────────────────────────
	deleteBtn := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
		contact := contactSelect.Selected
		if contact == "" {
			return
		}
		dialog.ShowConfirm("Delete history",
			fmt.Sprintf("Delete all messages with %s?", contact),
			func(ok bool) {
				if !ok || chatStore == nil {
					return
				}
				// Collect image file paths before removing DB records.
				paths, err := chatStore.MediaPaths(contact)
				if err != nil {
					log.Printf("chat: media paths: %v", err)
				}
				if err := chatStore.DeleteContact(contact); err != nil {
					dialog.ShowError(err, w)
					return
				}
				for _, p := range paths {
					if removeErr := os.Remove(p); removeErr != nil && !os.IsNotExist(removeErr) {
						log.Printf("chat: remove image %s: %v", p, removeErr)
					}
				}
				messages = nil
				rebuildMessages()
			}, w)
	})
	deleteBtn.Importance = widget.DangerImportance

	// ── Image file helpers ────────────────────────────────────────────────────

	imgDir := filepath.Join(dataDir, "images")

	saveLocalFile := func(data []byte, ext, suffix string) (string, error) {
		if err := os.MkdirAll(imgDir, 0700); err != nil {
			return "", fmt.Errorf("create images dir: %w", err)
		}
		name := fmt.Sprintf("%d%s%s", time.Now().UnixNano(), suffix, ext)
		path := filepath.Join(imgDir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			return "", fmt.Errorf("write image: %w", err)
		}
		return path, nil
	}

	// ── Send image button ─────────────────────────────────────────────────────
	sendImageBtn := widget.NewButtonWithIcon("", theme.FileImageIcon(), func() {
		contact := contactSelect.Selected
		if contact == "" {
			dialog.ShowError(errorf("select a contact first"), w)
			return
		}

		fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
			if err != nil || r == nil {
				return
			}
			defer r.Close()

			rawData, err := io.ReadAll(r)
			if err != nil {
				dialog.ShowError(fmt.Errorf("read image: %w", err), w)
				return
			}

			// Encrypt original bytes → pack into PNG container.
			encPNG, err := chat.EncryptImageForContact(rawData, contact)
			if err != nil {
				dialog.ShowError(err, w)
				return
			}

			// Save original image locally (original format) for display.
			ext := filepath.Ext(r.URI().Name())
			if ext == "" {
				ext = chat.SniffExtension(rawData)
			}
			localPath, err := saveLocalFile(rawData, ext, "_sent")
			if err != nil {
				dialog.ShowError(err, w)
				return
			}

			if chatStore != nil {
				chatStore.Save(chat.Message{ //nolint:errcheck
					Contact:   contact,
					Direction: chat.Sent,
					Timestamp: time.Now(),
					Plaintext: "📎 Image",
					Kind:      chat.KindImage,
					MediaPath: localPath,
				})
			}
			loadMessages(contact)

			// Offer to export the encrypted PNG so the user can share it.
			saveFd := dialog.NewFileSave(func(wc fyne.URIWriteCloser, saveErr error) {
				if saveErr != nil || wc == nil {
					return
				}
				defer wc.Close()
				if _, writeErr := wc.Write(encPNG); writeErr != nil {
					log.Printf("chat: write encrypted png: %v", writeErr)
				}
			}, w)
			saveFd.SetFileName("image_encrypted.png")
			saveFd.Show()
		}, w)

		fd.SetFilter(storage.NewExtensionFileFilter(
			[]string{".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp"},
		))
		fd.Show()
	})
	sendImageBtn.Importance = widget.MediumImportance

	// ── Receive image button ──────────────────────────────────────────────────
	receiveImageBtn := widget.NewButtonWithIcon("Receive image", theme.DownloadIcon(), func() {
		contact := contactSelect.Selected
		if contact == "" {
			dialog.ShowError(errorf("select a contact first"), w)
			return
		}

		fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
			if err != nil || r == nil {
				return
			}
			defer r.Close()

			encPNG, err := io.ReadAll(r)
			if err != nil {
				dialog.ShowError(fmt.Errorf("read file: %w", err), w)
				return
			}

			rawData, err := chat.DecryptImageFromContact(encPNG, contact)
			if err != nil {
				dialog.ShowError(err, w)
				return
			}

			ext := chat.SniffExtension(rawData)
			localPath, err := saveLocalFile(rawData, ext, "_recv")
			if err != nil {
				dialog.ShowError(err, w)
				return
			}

			if chatStore != nil {
				chatStore.Save(chat.Message{ //nolint:errcheck
					Contact:   contact,
					Direction: chat.Received,
					Timestamp: time.Now(),
					Plaintext: "📎 Image",
					Kind:      chat.KindImage,
					MediaPath: localPath,
				})
			}
			loadMessages(contact)
		}, w)

		fd.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
		fd.Show()
	})

	// ── Text compose area ─────────────────────────────────────────────────────
	composeEntry := widget.NewEntry()
	composeEntry.SetPlaceHolder("Type a message…")

	var doSend func()
	composeEntry.OnSubmitted = func(_ string) { doSend() }

	sendBtn := widget.NewButtonWithIcon("", theme.MailSendIcon(), nil)
	sendBtn.Importance = widget.HighImportance

	doSend = func() {
		contact := contactSelect.Selected
		if contact == "" {
			dialog.ShowError(errorf("select a contact first"), w)
			return
		}
		text := strings.TrimSpace(composeEntry.Text)
		if text == "" {
			return
		}
		token, err := chat.EncryptForContact(text, contact)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		fyne.CurrentApp().Clipboard().SetContent(token)
		if chatStore != nil {
			chatStore.Save(chat.Message{ //nolint:errcheck
				Contact:   contact,
				Direction: chat.Sent,
				Timestamp: time.Now(),
				Plaintext: text,
				Token:     token,
			})
		}
		composeEntry.SetText("")
		loadMessages(contact)
		dialog.ShowInformation("Copied", "Encrypted token copied to clipboard.\nSend it to your contact via any channel.", w)
	}
	sendBtn.OnTapped = doSend

	// ── Receive / paste text ──────────────────────────────────────────────────
	pasteDecryptBtn := widget.NewButtonWithIcon("Paste & decrypt", theme.ContentPasteIcon(), func() {
		contact := contactSelect.Selected
		if contact == "" {
			dialog.ShowError(errorf("select a contact first"), w)
			return
		}
		token := strings.TrimSpace(fyne.CurrentApp().Clipboard().Content())
		if token == "" {
			dialog.ShowError(errorf("clipboard is empty"), w)
			return
		}
		plain, err := chat.DecryptFromContact(token, contact)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		if chatStore != nil {
			chatStore.Save(chat.Message{ //nolint:errcheck
				Contact:   contact,
				Direction: chat.Received,
				Timestamp: time.Now(),
				Plaintext: plain,
				Token:     token,
			})
		}
		loadMessages(contact)
	})

	// ── Layout ────────────────────────────────────────────────────────────────
	topBar := container.NewBorder(nil, nil,
		widget.NewLabel("To:"),
		deleteBtn,
		contactSelect,
	)

	composeRow := container.NewBorder(nil, nil, sendImageBtn, sendBtn, composeEntry)

	bottomBar := container.NewVBox(
		widget.NewSeparator(),
		container.NewGridWithColumns(2, pasteDecryptBtn, receiveImageBtn),
		composeRow,
	)

	return container.NewBorder(topBar, bottomBar, nil, nil, msgScroll)
}
