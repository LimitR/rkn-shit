package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rknshit-phone/internal/call"
	"rknshit-phone/internal/keys"
)

func makeHomeScreen(w fyne.Window, onCallStart func(cfg call.Config)) fyne.CanvasObject {
	// ── Link input ────────────────────────────────────────────────────────────
	linkEntry := widget.NewEntry()
	linkEntry.SetPlaceHolder(T("home.link_placeholder"))
	linkEntry.Wrapping = fyne.TextWrapBreak

	pasteBtn := widget.NewButtonWithIcon(T("home.paste_btn"), theme.ContentPasteIcon(), func() {
		linkEntry.SetText(fyne.CurrentApp().Clipboard().Content())
	})

	linkRow := container.NewBorder(nil, nil, nil, pasteBtn, linkEntry)

	// ── Mode selector (VK path only) ──────────────────────────────────────────
	modeSelect := widget.NewSelect([]string{"Caller", "Receiver"}, nil)
	modeSelect.SetSelected("Caller")

	// ── X25519 contact selector (Telemost path) ───────────────────────────────
	const noEncryptionOption = "No encryption (plain)"
	x25519ContactSelect := widget.NewSelect([]string{noEncryptionOption}, nil)
	x25519ContactSelect.SetSelected(noEncryptionOption)

	refreshX25519Contacts := func() {
		contacts, _ := keys.LoadX25519Contacts()
		names := []string{noEncryptionOption}
		for n := range contacts {
			names = append(names, n)
		}
		x25519ContactSelect.Options = names
		if x25519ContactSelect.Selected == "" {
			x25519ContactSelect.SetSelected(noEncryptionOption)
		}
		x25519ContactSelect.Refresh()
	}
	refreshX25519Contacts()

	// ── RSA contact selector (VK caller path) ─────────────────────────────────
	rsaContactSelect := widget.NewSelect([]string{}, nil)

	refreshRSAContacts := func() {
		contacts, _ := keys.LoadContacts()
		names := make([]string, 0, len(contacts))
		for n := range contacts {
			names = append(names, n)
		}
		rsaContactSelect.Options = names
		if len(names) > 0 && rsaContactSelect.Selected == "" {
			rsaContactSelect.SetSelected(names[0])
		}
		rsaContactSelect.Refresh()
	}
	refreshRSAContacts()

	// ── Peer code / port inputs (VK path) ─────────────────────────────────────
	peerCodeEntry := widget.NewEntry()
	peerCodeEntry.SetPlaceHolder("ip:port — from receiver's screen")

	portEntry := widget.NewEntry()
	portEntry.SetPlaceHolder(T("home.listen_port"))

	// ── Sections (shown/hidden based on link type + mode) ─────────────────────
	telemostCard := widget.NewCard("", T("home.enc_card"), container.NewVBox(
		widget.NewLabel(T("home.contact_x25519")),
		x25519ContactSelect,
	))

	modeCard := widget.NewCard("", T("home.mode_card"), container.NewVBox(
		modeSelect,
	))

	vkCallerCard := widget.NewCard("", T("home.vk_caller_card"), container.NewVBox(
		widget.NewLabel(T("home.contact_rsa")),
		rsaContactSelect,
		widget.NewLabel(T("home.receiver_code")),
		peerCodeEntry,
	))

	vkReceiverCard := widget.NewCard("", T("home.vk_receiver_card"), container.NewVBox(
		widget.NewLabel(T("home.listen_port")),
		portEntry,
	))

	// ── Visibility logic ──────────────────────────────────────────────────────
	updateVisibility := func() {
		link := strings.ToLower(linkEntry.Text)
		isTelemost := strings.Contains(link, "telemost")
		isReceiver := modeSelect.Selected == "Receiver"

		if isTelemost {
			modeCard.Hide()
			telemostCard.Show()
			vkCallerCard.Hide()
			vkReceiverCard.Hide()
		} else if isReceiver {
			modeCard.Show()
			telemostCard.Hide()
			vkCallerCard.Hide()
			vkReceiverCard.Show()
		} else {
			modeCard.Show()
			telemostCard.Hide()
			vkCallerCard.Show()
			vkReceiverCard.Hide()
		}
	}

	linkEntry.OnChanged = func(_ string) { updateVisibility() }
	modeSelect.OnChanged = func(_ string) { updateVisibility() }
	updateVisibility()

	// ── Start button ──────────────────────────────────────────────────────────
	startBtn := widget.NewButtonWithIcon(T("home.start_btn"), theme.MediaPlayIcon(), func() {
		link := strings.TrimSpace(linkEntry.Text)
		if link == "" {
			dialog.ShowError(errorf(T("home.err_no_link")), w)
			return
		}

		isTelemost := strings.Contains(strings.ToLower(link), "telemost")

		if isTelemost {
			var sharedKey []byte
			contact := x25519ContactSelect.Selected
			if contact != "" && contact != noEncryptionOption {
				if !keys.HasX25519Pair() {
					dialog.ShowError(errorf(T("home.err_no_x25519")), w)
					return
				}
				contacts, err := keys.LoadX25519Contacts()
				if err != nil {
					dialog.ShowError(err, w)
					return
				}
				theirPub, ok := contacts[contact]
				if !ok {
					dialog.ShowError(errorf(T("home.err_no_contact")), w)
					return
				}
				myPriv, err := keys.LoadX25519PrivateKey()
				if err != nil {
					dialog.ShowError(err, w)
					return
				}
				sharedKey, err = keys.DeriveSharedKey(myPriv, theirPub)
				if err != nil {
					dialog.ShowError(errorf("key derivation: "+err.Error()), w)
					return
				}
			}
			onCallStart(call.Config{Link: link, SharedKey: sharedKey})
			return
		}

		// VK TURN path
		if !keys.HasKeyPair() {
			dialog.ShowError(errorf(T("home.err_no_rsa")), w)
			return
		}

		mode := call.ModeCaller
		if modeSelect.Selected == "Receiver" {
			mode = call.ModeReceiver
		}

		var receiverPub string
		if mode == call.ModeCaller {
			contact := rsaContactSelect.Selected
			if contact == "" {
				dialog.ShowError(errorf(T("home.err_select_rsa")), w)
				return
			}
			contacts, err := keys.LoadContacts()
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
			var ok bool
			receiverPub, ok = contacts[contact]
			if !ok {
				dialog.ShowError(errorf(T("home.err_no_contact")), w)
				return
			}
		}

		ownPriv, err := keys.LoadPrivateKey()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}

		onCallStart(call.Config{
			Mode:           mode,
			Link:           link,
			ReceiverPubPEM: receiverPub,
			OwnPrivPEM:     ownPriv,
			PeerCode:       strings.TrimSpace(peerCodeEntry.Text),
			Port:           strings.TrimSpace(portEntry.Text),
		})
	})
	startBtn.Importance = widget.HighImportance

	return container.NewBorder(
		nil,
		container.NewPadded(container.NewPadded(startBtn)),
		nil, nil,
		container.NewVScroll(container.NewVBox(
			widget.NewCard("", T("home.link_card"), linkRow),
			modeCard,
			telemostCard,
			vkCallerCard,
			vkReceiverCard,
		)),
	)
}
