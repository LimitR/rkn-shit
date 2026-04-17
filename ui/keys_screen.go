package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rknshit-phone/internal/keys"
)

func makeKeysScreen(w fyne.Window) fyne.CanvasObject {
	scroll := container.NewVScroll(container.NewVBox(
		makeX25519Section(w),
		makeRSASection(w),
	))
	return scroll
}

// ── X25519 section (Telemost calls) ──────────────────────────────────────────

func makeX25519Section(w fyne.Window) fyne.CanvasObject {
	statusLabel := widget.NewLabel("")
	pubKeyLabel := widget.NewLabel("")
	pubKeyLabel.Wrapping = fyne.TextWrapBreak

	setStatus := func(hasKey bool) {
		if hasKey {
			statusLabel.SetText("Key present")
		} else {
			statusLabel.SetText("No key — generate one below")
		}
	}

	loadX25519 := func() {
		pub, err := keys.LoadX25519PublicKey()
		if err != nil {
			setStatus(false)
			pubKeyLabel.SetText("")
			return
		}
		setStatus(true)
		pubKeyLabel.SetText(pub)
	}
	loadX25519()

	generateBtn := widget.NewButtonWithIcon("Generate X25519 key", theme.DocumentCreateIcon(), func() {
		do := func() {
			priv, pub, err := keys.GenerateX25519Pair()
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
			if err := keys.SaveX25519Pair(priv, pub); err != nil {
				dialog.ShowError(err, w)
				return
			}
			loadX25519()
			dialog.ShowInformation("Done", "X25519 key pair generated.\nShare your public key with contacts.", w)
		}
		msg := "Generate a new X25519 key pair?\nShare the public key with each contact."
		if keys.HasX25519Pair() {
			msg = "Replace X25519 key pair?\nThis will break existing shared keys with all contacts."
		}
		dialog.ShowConfirm("Generate X25519 key", msg, func(ok bool) {
			if ok {
				do()
			}
		}, w)
	})

	copyBtn := widget.NewButtonWithIcon("Copy public key", theme.ContentCopyIcon(), func() {
		pub, err := keys.LoadX25519PublicKey()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		fyne.CurrentApp().Clipboard().SetContent(pub)
		dialog.ShowInformation("Copied", "X25519 public key copied.\nShare it with your Telemost contacts.", w)
	})

	// X25519 contacts list
	x25519ContactList, _ := makeContactList(w,
		keys.LoadX25519Contacts,
		func(name, key string) error { return keys.SaveX25519Contact(name, key) },
		keys.RemoveX25519Contact,
		"Paste their X25519 public key (base64) here",
		nil,
	)

	return widget.NewCard("X25519 — Telemost calls", "", container.NewVBox(
		statusLabel,
		pubKeyLabel,
		container.NewGridWithColumns(2, generateBtn, copyBtn),
		widget.NewSeparator(),
		widget.NewLabel("Contacts:"),
		x25519ContactList,
	))
}

// ── RSA section (VK calls) ────────────────────────────────────────────────────

func makeRSASection(w fyne.Window) fyne.CanvasObject {
	statusLabel := widget.NewLabel("")
	fingerprintLabel := widget.NewLabel("")
	fingerprintLabel.Wrapping = fyne.TextWrapBreak

	// Progress spinner shown during slow RSA-4096 generation.
	spinner := widget.NewProgressBarInfinite()
	spinner.Hide()

	generateBtn := widget.NewButtonWithIcon("Generate RSA-4096 key", theme.DocumentCreateIcon(), nil)
	copyPubBtn := widget.NewButtonWithIcon("Copy public key", theme.ContentCopyIcon(), func() {
		pub, err := keys.LoadPublicKey()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		fyne.CurrentApp().Clipboard().SetContent(pub)
		dialog.ShowInformation("Copied", "RSA public key copied.", w)
	})

	loadOwnKey := func() {
		pub, err := keys.LoadPublicKey()
		if err != nil {
			statusLabel.SetText("No key — generate one below")
			fingerprintLabel.SetText("")
			return
		}
		statusLabel.SetText("Key present")
		fp, _ := keys.Fingerprint(pub)
		fingerprintLabel.SetText("Fingerprint:\n" + fp)
	}
	loadOwnKey()

	doGenerate := func() {
		spinner.Show()
		generateBtn.Disable()
		copyPubBtn.Disable()
		statusLabel.SetText("Generating…")
		fingerprintLabel.SetText("")

		go func() {
			priv, pub, err := keys.GenerateKeyPair()
			fyne.Do(func() {
				spinner.Hide()
				generateBtn.Enable()
				copyPubBtn.Enable()
				if err != nil {
					dialog.ShowError(err, w)
					loadOwnKey()
					return
				}
				if err := keys.SaveKeyPair(priv, pub); err != nil {
					dialog.ShowError(err, w)
					loadOwnKey()
					return
				}
				loadOwnKey()
				dialog.ShowInformation("Done", "New RSA-4096 key pair generated and saved.", w)
			})
		}()
	}

	generateBtn.OnTapped = func() {
		msg := "Generate a new RSA-4096 key pair?\nThis takes a few seconds."
		if keys.HasKeyPair() {
			msg = "Replace RSA-4096 key pair?\nVK contacts with your old key won't be able to reach you."
		}
		dialog.ShowConfirm("Generate RSA-4096 key", msg, func(ok bool) {
			if ok {
				doGenerate()
			}
		}, w)
	}

	rsaContactList, _ := makeContactList(w,
		keys.LoadContacts,
		func(name, key string) error { return keys.SaveContact(name, key) },
		keys.RemoveContact,
		"Paste their RSA public key PEM here",
		func(name string, contacts map[string]string) string {
			fp, _ := keys.Fingerprint(contacts[name])
			return fp
		},
	)

	return widget.NewCard("RSA-4096 — VK calls", "", container.NewVBox(
		statusLabel,
		fingerprintLabel,
		spinner,
		container.NewGridWithColumns(2, generateBtn, copyPubBtn),
		widget.NewSeparator(),
		widget.NewLabel("Contacts:"),
		rsaContactList,
	))
}

// ── Shared contact list builder ───────────────────────────────────────────────

func makeContactList(
	w fyne.Window,
	load func() (map[string]string, error),
	save func(name, key string) error,
	remove func(name string) error,
	keyPlaceholder string,
	fingerprintFn func(name string, contacts map[string]string) string,
) (fyne.CanvasObject, func()) {
	contactList := widget.NewList(
		func() int { return 0 },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.ListItemID, obj fyne.CanvasObject) {},
	)

	var (
		contactNames    []string
		selectedContact string
	)

	refresh := func() {
		contacts, err := load()
		if err != nil {
			return
		}
		contactNames = make([]string, 0, len(contacts))
		for name := range contacts {
			contactNames = append(contactNames, name)
		}
		contactList.Length = func() int { return len(contactNames) }
		contactList.UpdateItem = func(id widget.ListItemID, obj fyne.CanvasObject) {
			label := obj.(*widget.Label)
			if int(id) >= len(contactNames) {
				return
			}
			name := contactNames[id]
			if fingerprintFn != nil {
				contacts2, _ := load()
				fp := fingerprintFn(name, contacts2)
				if fp != "" {
					label.SetText(name + "\n  " + fp)
					return
				}
			}
			label.SetText(name)
		}
		contactList.Refresh()
	}
	refresh()

	contactList.OnSelected = func(id widget.ListItemID) {
		if int(id) < len(contactNames) {
			selectedContact = contactNames[id]
		}
	}

	addBtn := widget.NewButtonWithIcon("Add contact", theme.ContentAddIcon(), func() {
		nameEntry := widget.NewEntry()
		nameEntry.SetPlaceHolder("Contact name")
		keyEntry := widget.NewMultiLineEntry()
		keyEntry.SetPlaceHolder(keyPlaceholder)
		keyEntry.Wrapping = fyne.TextWrapBreak

		pasteKeyBtn := widget.NewButtonWithIcon("Paste key", theme.ContentPasteIcon(), func() {
			keyEntry.SetText(fyne.CurrentApp().Clipboard().Content())
		})

		form := container.NewVBox(
			widget.NewLabel("Name:"), nameEntry,
			widget.NewLabel("Key:"),
			container.NewBorder(nil, nil, nil, pasteKeyBtn, keyEntry),
		)
		dialog.ShowCustomConfirm("Add contact", "Add", "Cancel", form, func(ok bool) {
			if !ok {
				return
			}
			if nameEntry.Text == "" || keyEntry.Text == "" {
				dialog.ShowError(errorf("name and key are required"), w)
				return
			}
			if err := save(nameEntry.Text, keyEntry.Text); err != nil {
				dialog.ShowError(err, w)
				return
			}
			refresh()
		}, w)
	})

	deleteBtn := widget.NewButtonWithIcon("Delete", theme.DeleteIcon(), func() {
		if selectedContact == "" {
			dialog.ShowInformation("No selection", "Select a contact first.", w)
			return
		}
		name := selectedContact
		dialog.ShowConfirm("Delete contact", "Delete "+name+"?", func(ok bool) {
			if !ok {
				return
			}
			if err := remove(name); err != nil {
				dialog.ShowError(err, w)
				return
			}
			selectedContact = ""
			refresh()
		}, w)
	})
	deleteBtn.Importance = widget.DangerImportance

	box := container.NewVBox(
		contactList,
		container.NewGridWithColumns(2, addBtn, deleteBtn),
	)
	return box, refresh
}
