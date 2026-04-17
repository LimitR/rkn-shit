package ui

import (
	"bytes"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"rknshit-phone/internal/chat"
	"rknshit-phone/internal/keys"
	"rknshit-phone/internal/stego"
)

func makeStegoScreen(w fyne.Window) fyne.CanvasObject {
	// ── Key selector (shared by encode and decode) ────────────────────────────
	// "None" = no encryption (plaintext stego, anyone can extract the message).
	// Any X25519 contact = AES-256-GCM encrypted with ECDH shared key.
	const noKeyOption = "No encryption (plaintext embed)"
	keySelect := widget.NewSelect([]string{noKeyOption}, nil)
	keySelect.SetSelected(noKeyOption)

	refreshKeyContacts := func() {
		names := []string{noKeyOption}
		if x, err := keys.LoadX25519Contacts(); err == nil {
			for n := range x {
				names = append(names, n)
			}
		}
		keySelect.Options = names
		keySelect.Refresh()
	}
	refreshKeyContacts()

	// resolveKey returns the shared key for the current selection, or nil.
	resolveKey := func() ([]byte, error) {
		sel := keySelect.Selected
		if sel == "" || sel == noKeyOption {
			return nil, nil
		}
		key, err := chat.SharedKeyForContactExported(sel)
		if err != nil {
			return nil, fmt.Errorf("cannot derive key for %q: %w", sel, err)
		}
		return key, nil
	}

	// ── Encode section ────────────────────────────────────────────────────────
	var srcURI fyne.URI

	srcLabel := widget.NewLabel("No image selected")
	srcLabel.Wrapping = fyne.TextWrapBreak

	pickSrcBtn := widget.NewButton("Choose source PNG…", func() {
		fd := dialog.NewFileOpen(func(f fyne.URIReadCloser, err error) {
			if err != nil || f == nil {
				return
			}
			srcURI = f.URI()
			srcLabel.SetText(srcURI.Path())
			f.Close() //nolint:errcheck
		}, w)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
		fd.Show()
	})

	msgEntry := widget.NewMultiLineEntry()
	msgEntry.SetPlaceHolder("Message to hide in image…")
	msgEntry.Wrapping = fyne.TextWrapBreak

	encodeBtn := widget.NewButton("Encode & save output PNG…", func() {
		if srcURI == nil {
			dialog.ShowError(errorf("choose a source PNG first"), w)
			return
		}
		msg := strings.TrimSpace(msgEntry.Text)
		if msg == "" {
			dialog.ShowError(errorf("message is empty"), w)
			return
		}
		key, err := resolveKey()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}

		// Read source image.
		r, err := storage.Reader(srcURI)
		if err != nil {
			dialog.ShowError(fmt.Errorf("open source: %w", err), w)
			return
		}

		var buf bytes.Buffer
		encErr := stego.EncodePNGStream(r, &buf, msg, key)
		r.Close() //nolint:errcheck
		if encErr != nil {
			dialog.ShowError(encErr, w)
			return
		}

		encoded := buf.Bytes()

		// Let user pick save location.
		fd := dialog.NewFileSave(func(f fyne.URIWriteCloser, err error) {
			if err != nil || f == nil {
				return
			}
			_, werr := f.Write(encoded)
			f.Close() //nolint:errcheck
			if werr != nil {
				dialog.ShowError(fmt.Errorf("write: %w", werr), w)
				return
			}
			encLabel := "plaintext"
			if key != nil {
				encLabel = "AES-256-GCM encrypted"
			}
			dialog.ShowInformation("Done",
				fmt.Sprintf("Message hidden (%s).\nFile saved.", encLabel), w)
		}, w)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
		fd.SetFileName("output_stego.png")
		fd.Show()
	})

	// ── Decode section ────────────────────────────────────────────────────────
	var decURI fyne.URI

	decLabel := widget.NewLabel("No image selected")
	decLabel.Wrapping = fyne.TextWrapBreak

	pickDecBtn := widget.NewButton("Choose stego PNG…", func() {
		fd := dialog.NewFileOpen(func(f fyne.URIReadCloser, err error) {
			if err != nil || f == nil {
				return
			}
			decURI = f.URI()
			decLabel.SetText(decURI.Path())
			f.Close() //nolint:errcheck
		}, w)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
		fd.Show()
	})

	resultEntry := widget.NewMultiLineEntry()
	resultEntry.SetPlaceHolder("Extracted message will appear here…")
	resultEntry.Wrapping = fyne.TextWrapBreak
	resultEntry.Disable()

	decodeBtn := widget.NewButton("Decode hidden message", func() {
		if decURI == nil {
			dialog.ShowError(errorf("choose a stego PNG first"), w)
			return
		}
		key, err := resolveKey()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}

		r, err := storage.Reader(decURI)
		if err != nil {
			dialog.ShowError(fmt.Errorf("open image: %w", err), w)
			return
		}
		msg, decErr := stego.DecodePNGStream(r, key)
		r.Close() //nolint:errcheck
		if decErr != nil {
			dialog.ShowError(decErr, w)
			return
		}
		resultEntry.Enable()
		resultEntry.SetText(msg)
		resultEntry.Disable()
	})

	copyResultBtn := widget.NewButton("Copy extracted message", func() {
		if t := resultEntry.Text; t != "" {
			fyne.CurrentApp().Clipboard().SetContent(t)
		}
	})

	// ── Layout ────────────────────────────────────────────────────────────────
	keyRow := container.NewVBox(
		widget.NewRichTextFromMarkdown("**Encryption key (X25519 contact)**"),
		keySelect,
	)

	encodeSection := container.NewVBox(
		widget.NewRichTextFromMarkdown("### Encode — hide message in PNG"),
		container.NewBorder(nil, nil, nil, pickSrcBtn, srcLabel),
		msgEntry,
		encodeBtn,
	)

	decodeSection := container.NewVBox(
		widget.NewSeparator(),
		widget.NewRichTextFromMarkdown("### Decode — extract from PNG"),
		container.NewBorder(nil, nil, nil, pickDecBtn, decLabel),
		decodeBtn,
		resultEntry,
		copyResultBtn,
	)

	return container.NewVScroll(container.NewVBox(
		keyRow,
		widget.NewSeparator(),
		encodeSection,
		decodeSection,
	))
}
