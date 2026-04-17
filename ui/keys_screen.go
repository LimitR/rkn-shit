package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rknshit-phone/internal/keys"
)

func makeKeysScreen(w fyne.Window, prefs fyne.Preferences, rebuild func()) fyne.CanvasObject {
	// ── Language toggle ───────────────────────────────────────────────────────
	langToggle := widget.NewButton(T("lang.switch_to"), func() {
		if currentLang == langRU {
			setLang(langEN, prefs)
		} else {
			setLang(langRU, prefs)
		}
		rebuild()
	})
	langToggle.Importance = widget.LowImportance

	langRow := container.NewBorder(nil, nil,
		widget.NewLabel(T("lang.label")+":"),
		langToggle,
		nil,
	)

	return container.NewVScroll(container.NewVBox(
		container.NewPadded(langRow),
		widget.NewSeparator(),
		makeX25519Section(w),
		makeRSASection(w),
	))
}

// ── X25519 section (Telemost calls) ──────────────────────────────────────────

func makeX25519Section(w fyne.Window) fyne.CanvasObject {
	statusLabel := widget.NewLabel("")
	pubKeyLabel := widget.NewLabel("")
	pubKeyLabel.Wrapping = fyne.TextWrapBreak

	setStatus := func(hasKey bool) {
		if hasKey {
			statusLabel.SetText(T("keys.key_present"))
		} else {
			statusLabel.SetText(T("keys.no_key"))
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

	generateBtn := widget.NewButtonWithIcon(T("keys.gen_x25519_btn"), theme.DocumentCreateIcon(), func() {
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
			dialog.ShowInformation(T("keys.done"), T("keys.x25519_done"), w)
		}
		msg := T("keys.x25519_gen_new")
		if keys.HasX25519Pair() {
			msg = T("keys.x25519_gen_replace")
		}
		dialog.ShowConfirm(T("keys.gen_x25519_btn"), msg, func(ok bool) {
			if ok {
				do()
			}
		}, w)
	})

	copyBtn := widget.NewButtonWithIcon(T("keys.copy_pub_btn"), theme.ContentCopyIcon(), func() {
		pub, err := keys.LoadX25519PublicKey()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		fyne.CurrentApp().Clipboard().SetContent(pub)
		dialog.ShowInformation(T("keys.copied"), T("keys.x25519_copied"), w)
	})

	x25519ContactList, _ := makeContactList(w,
		keys.LoadX25519Contacts,
		func(name, key string) error { return keys.SaveX25519Contact(name, key) },
		keys.RemoveX25519Contact,
		T("keys.x25519_key_placeholder"),
		nil,
	)

	return widget.NewCard(T("keys.x25519_card"), "", container.NewVBox(
		statusLabel,
		pubKeyLabel,
		container.NewGridWithColumns(2, generateBtn, copyBtn),
		widget.NewSeparator(),
		widget.NewLabel(T("keys.contacts")),
		x25519ContactList,
	))
}

// ── RSA section (VK calls) ────────────────────────────────────────────────────

func makeRSASection(w fyne.Window) fyne.CanvasObject {
	statusLabel := widget.NewLabel("")
	fingerprintLabel := widget.NewLabel("")
	fingerprintLabel.Wrapping = fyne.TextWrapBreak

	spinner := widget.NewProgressBarInfinite()
	spinner.Hide()

	generateBtn := widget.NewButtonWithIcon(T("keys.gen_rsa_btn"), theme.DocumentCreateIcon(), nil)
	copyPubBtn := widget.NewButtonWithIcon(T("keys.copy_pub_btn"), theme.ContentCopyIcon(), func() {
		pub, err := keys.LoadPublicKey()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		fyne.CurrentApp().Clipboard().SetContent(pub)
		dialog.ShowInformation(T("keys.copied"), T("keys.rsa_copied"), w)
	})

	loadOwnKey := func() {
		pub, err := keys.LoadPublicKey()
		if err != nil {
			statusLabel.SetText(T("keys.no_key"))
			fingerprintLabel.SetText("")
			return
		}
		statusLabel.SetText(T("keys.key_present"))
		fp, _ := keys.Fingerprint(pub)
		fingerprintLabel.SetText(T("keys.fingerprint") + fp)
	}
	loadOwnKey()

	doGenerate := func() {
		spinner.Show()
		generateBtn.Disable()
		copyPubBtn.Disable()
		statusLabel.SetText(T("keys.generating"))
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
				dialog.ShowInformation(T("keys.done"), T("keys.rsa_done"), w)
			})
		}()
	}

	generateBtn.OnTapped = func() {
		msg := T("keys.rsa_gen_new")
		if keys.HasKeyPair() {
			msg = T("keys.rsa_gen_replace")
		}
		dialog.ShowConfirm(T("keys.gen_rsa_btn"), msg, func(ok bool) {
			if ok {
				doGenerate()
			}
		}, w)
	}

	rsaContactList, _ := makeContactList(w,
		keys.LoadContacts,
		func(name, key string) error { return keys.SaveContact(name, key) },
		keys.RemoveContact,
		T("keys.rsa_key_placeholder"),
		func(name string, contacts map[string]string) string {
			fp, _ := keys.Fingerprint(contacts[name])
			return fp
		},
	)

	return widget.NewCard(T("keys.rsa_card"), "", container.NewVBox(
		statusLabel,
		fingerprintLabel,
		spinner,
		container.NewGridWithColumns(2, generateBtn, copyPubBtn),
		widget.NewSeparator(),
		widget.NewLabel(T("keys.contacts")),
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

	addBtn := widget.NewButtonWithIcon(T("keys.add_contact_btn"), theme.ContentAddIcon(), func() {
		nameEntry := widget.NewEntry()
		nameEntry.SetPlaceHolder(T("keys.add_dlg_name"))
		keyEntry := widget.NewMultiLineEntry()
		keyEntry.SetPlaceHolder(keyPlaceholder)
		keyEntry.Wrapping = fyne.TextWrapBreak

		pasteKeyBtn := widget.NewButtonWithIcon(T("keys.paste_key_btn"), theme.ContentPasteIcon(), func() {
			keyEntry.SetText(fyne.CurrentApp().Clipboard().Content())
		})

		form := container.NewVBox(
			widget.NewLabel(T("keys.add_dlg_name")), nameEntry,
			widget.NewLabel(T("keys.add_dlg_key")),
			container.NewBorder(nil, nil, nil, pasteKeyBtn, keyEntry),
		)
		dialog.ShowCustomConfirm(T("keys.add_title"), T("keys.add_confirm"), T("keys.add_cancel"), form, func(ok bool) {
			if !ok {
				return
			}
			if nameEntry.Text == "" || keyEntry.Text == "" {
				dialog.ShowError(errorf(T("keys.err_name_key")), w)
				return
			}
			if err := save(nameEntry.Text, keyEntry.Text); err != nil {
				dialog.ShowError(err, w)
				return
			}
			refresh()
		}, w)
	})

	deleteBtn := widget.NewButtonWithIcon(T("keys.delete_btn"), theme.DeleteIcon(), func() {
		if selectedContact == "" {
			dialog.ShowInformation(T("keys.no_selection_title"), T("keys.no_selection_msg"), w)
			return
		}
		name := selectedContact
		dialog.ShowConfirm(T("keys.delete_contact_title"),
			fmt.Sprintf(T("keys.delete_contact_confirm"), name),
			func(ok bool) {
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

	listScroll := container.NewVScroll(contactList)
	listScroll.SetMinSize(fyne.NewSize(0, 180))

	box := container.NewVBox(
		listScroll,
		container.NewGridWithColumns(2, addBtn, deleteBtn),
	)
	return box, refresh
}
