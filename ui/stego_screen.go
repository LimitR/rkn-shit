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

	srcLabel := widget.NewLabel(T("stego.no_src"))
	srcLabel.Wrapping = fyne.TextWrapBreak

	pickSrcBtn := widget.NewButton(T("stego.pick_src"), func() {
		fd := dialog.NewFileOpen(func(f fyne.URIReadCloser, err error) {
			if err != nil || f == nil {
				return
			}
			srcURI = f.URI()
			srcLabel.SetText(srcURI.Path())
			f.Close() //nolint:errcheck
		}, w)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
		fd.Resize(fyne.NewSize(600, 420))
		fd.Show()
	})

	msgEntry := widget.NewMultiLineEntry()
	msgEntry.SetPlaceHolder(T("stego.msg_placeholder"))
	msgEntry.Wrapping = fyne.TextWrapBreak
	msgEntry.SetMinRowsVisible(4)

	encodeBtn := widget.NewButton(T("stego.encode_btn"), func() {
		if srcURI == nil {
			dialog.ShowError(errorf(T("stego.err_no_src")), w)
			return
		}
		msg := strings.TrimSpace(msgEntry.Text)
		if msg == "" {
			dialog.ShowError(errorf(T("stego.err_no_msg")), w)
			return
		}
		key, err := resolveKey()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}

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
			encLabel := T("stego.done_plain")
			if key != nil {
				encLabel = T("stego.done_enc")
			}
			dialog.ShowInformation("Done", fmt.Sprintf(T("stego.done_msg"), encLabel), w)
		}, w)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
		fd.SetFileName("output_stego.png")
		fd.Resize(fyne.NewSize(600, 420))
		fd.Show()
	})
	encodeBtn.Importance = widget.HighImportance

	// ── Decode section ────────────────────────────────────────────────────────
	var decURI fyne.URI

	decLabel := widget.NewLabel(T("stego.no_dec"))
	decLabel.Wrapping = fyne.TextWrapBreak

	pickDecBtn := widget.NewButton(T("stego.pick_dec"), func() {
		fd := dialog.NewFileOpen(func(f fyne.URIReadCloser, err error) {
			if err != nil || f == nil {
				return
			}
			decURI = f.URI()
			decLabel.SetText(decURI.Path())
			f.Close() //nolint:errcheck
		}, w)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".png"}))
		fd.Resize(fyne.NewSize(600, 420))
		fd.Show()
	})

	resultEntry := widget.NewMultiLineEntry()
	resultEntry.SetPlaceHolder(T("stego.result_placeholder"))
	resultEntry.Wrapping = fyne.TextWrapBreak
	resultEntry.SetMinRowsVisible(4)
	resultEntry.Disable()

	decodeBtn := widget.NewButton(T("stego.decode_btn"), func() {
		if decURI == nil {
			dialog.ShowError(errorf(T("stego.err_no_dec")), w)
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
	decodeBtn.Importance = widget.HighImportance

	copyResultBtn := widget.NewButton(T("stego.copy_result"), func() {
		if t := resultEntry.Text; t != "" {
			fyne.CurrentApp().Clipboard().SetContent(t)
		}
	})

	// ── Layout ────────────────────────────────────────────────────────────────
	keyRow := container.NewVBox(
		widget.NewRichTextFromMarkdown(T("stego.key_label")),
		keySelect,
	)

	encodeSection := container.NewVBox(
		widget.NewRichTextFromMarkdown(T("stego.encode_header")),
		container.NewBorder(nil, nil, nil, pickSrcBtn, srcLabel),
		msgEntry,
		encodeBtn,
	)

	decodeSection := container.NewVBox(
		widget.NewSeparator(),
		widget.NewRichTextFromMarkdown(T("stego.decode_header")),
		container.NewBorder(nil, nil, nil, pickDecBtn, decLabel),
		decodeBtn,
		resultEntry,
		copyResultBtn,
	)

	return container.NewVScroll(container.NewVBox(
		container.NewPadded(keyRow),
		widget.NewSeparator(),
		container.NewPadded(encodeSection),
		container.NewPadded(decodeSection),
	))
}
