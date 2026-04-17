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
// reopening the DB on every tab switch or language change.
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
			content := m.Token
			if content == "" {
				content = m.Plaintext
			}
			fyne.CurrentApp().Clipboard().SetContent(content)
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
		l := widget.NewLabel(T("chat.image_unavailable"))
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
	contactSelect.PlaceHolder = T("chat.select_contact")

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
	deleteBtn := widget.NewButtonWithIcon(T("chat.delete_btn"), theme.DeleteIcon(), func() {
		contact := contactSelect.Selected
		if contact == "" {
			return
		}
		dialog.ShowConfirm(T("chat.delete_title"),
			fmt.Sprintf(T("chat.delete_confirm"), contact),
			func(ok bool) {
				if !ok || chatStore == nil {
					return
				}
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
	sendImageBtn := widget.NewButtonWithIcon(T("chat.photo_btn"), theme.FileImageIcon(), func() {
		contact := contactSelect.Selected
		if contact == "" {
			dialog.ShowError(errorf(T("chat.err_select")), w)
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

			encPNG, err := chat.EncryptImageForContact(rawData, contact)
			if err != nil {
				dialog.ShowError(err, w)
				return
			}

			origName := r.URI().Name()
			ext := filepath.Ext(origName)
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
					Plaintext: T("chat.image_label"),
					Kind:      chat.KindImage,
					MediaPath: localPath,
				})
			}
			loadMessages(contact)

			// Save encrypted PNG with derived name and copy its path to clipboard.
			baseName := strings.TrimSuffix(origName, filepath.Ext(origName))
			if baseName == "" {
				baseName = fmt.Sprintf("%d", time.Now().UnixNano())
			}
			encPath, err := saveLocalFile(encPNG, "_enc.png", "")
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
			namedPath := filepath.Join(imgDir, baseName+"_enc.png")
			if renameErr := os.Rename(encPath, namedPath); renameErr == nil {
				encPath = namedPath
			}
			fyne.CurrentApp().Clipboard().SetContent(encPath)
			dialog.ShowInformation(T("chat.encrypted"), fmt.Sprintf(T("chat.file_saved"), encPath), w)
		}, w)

		fd.SetFilter(storage.NewExtensionFileFilter(
			[]string{".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp"},
		))
		fd.Resize(fyne.NewSize(600, 420))
		fd.Show()
	})
	sendImageBtn.Importance = widget.MediumImportance

	// ── Receive image button ──────────────────────────────────────────────────
	receiveImageBtn := widget.NewButtonWithIcon(T("chat.receive_photo"), theme.DownloadIcon(), func() {
		contact := contactSelect.Selected
		if contact == "" {
			dialog.ShowError(errorf(T("chat.err_select")), w)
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
					Plaintext: T("chat.image_label"),
					Kind:      chat.KindImage,
					MediaPath: localPath,
				})
			}
			loadMessages(contact)
		}, w)

		fd.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
		fd.Resize(fyne.NewSize(600, 420))
		fd.Show()
	})

	// ── Text compose area ─────────────────────────────────────────────────────
	composeEntry := widget.NewEntry()
	composeEntry.SetPlaceHolder(T("chat.type_msg"))

	var doSend func()
	composeEntry.OnSubmitted = func(_ string) { doSend() }

	sendBtn := widget.NewButtonWithIcon("", theme.MailSendIcon(), nil)
	sendBtn.Importance = widget.HighImportance

	doSend = func() {
		contact := contactSelect.Selected
		if contact == "" {
			dialog.ShowError(errorf(T("chat.err_select")), w)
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
		dialog.ShowInformation(T("chat.copied"), T("chat.token_copied"), w)
	}
	sendBtn.OnTapped = doSend

	// ── Receive / paste text ──────────────────────────────────────────────────
	pasteDecryptBtn := widget.NewButtonWithIcon(T("chat.paste_decrypt"), theme.ContentPasteIcon(), func() {
		contact := contactSelect.Selected
		if contact == "" {
			dialog.ShowError(errorf(T("chat.err_select")), w)
			return
		}
		token := strings.TrimSpace(fyne.CurrentApp().Clipboard().Content())
		if token == "" {
			dialog.ShowError(errorf(T("chat.err_clipboard")), w)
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
		widget.NewLabel(T("chat.to")),
		deleteBtn,
		contactSelect,
	)

	composeRow := container.NewBorder(nil, nil, sendImageBtn, sendBtn, composeEntry)
	actionRow := container.NewGridWithColumns(2, pasteDecryptBtn, receiveImageBtn)

	bottomBar := container.NewVBox(
		widget.NewSeparator(),
		container.NewPadded(actionRow),
		container.NewPadded(composeRow),
	)

	return container.NewBorder(topBar, bottomBar, nil, nil, msgScroll)
}
