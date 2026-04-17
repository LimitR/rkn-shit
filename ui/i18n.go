package ui

import "fyne.io/fyne/v2"

type language string

const (
	langRU  language = "ru"
	langEN  language = "en"
	prefKey          = "language"
)

var currentLang = langRU

func initLang(prefs fyne.Preferences) {
	if prefs.String(prefKey) == string(langEN) {
		currentLang = langEN
	} else {
		currentLang = langRU
	}
}

func setLang(l language, prefs fyne.Preferences) {
	currentLang = l
	prefs.SetString(prefKey, string(l))
}

// T returns the translation for the given key in the current language.
// Falls back to the key itself if not found.
func T(key string) string {
	if m, ok := translations[currentLang]; ok {
		if s, ok2 := m[key]; ok2 {
			return s
		}
	}
	return key
}

var translations = map[language]map[string]string{
	langEN: {
		// ── Tabs ──────────────────────────────────────────────────────────────
		"tab.call":     "Call",
		"tab.messages": "Messages",
		"tab.stego":    "Stego",
		"tab.keys":     "Keys",

		// ── Language toggle ───────────────────────────────────────────────────
		"lang.label":     "Language",
		"lang.switch_to": "RU",

		// ── App / call screen header ──────────────────────────────────────────
		"app.active_call": "Active call",

		// ── Chat screen ───────────────────────────────────────────────────────
		"chat.to":                "To:",
		"chat.select_contact":    "Select contact…",
		"chat.delete_btn":        "Delete history",
		"chat.photo_btn":         "Photo",
		"chat.receive_photo":     "Receive photo",
		"chat.type_msg":          "Type a message…",
		"chat.paste_decrypt":     "Paste & decrypt",
		"chat.delete_title":      "Delete history",
		"chat.delete_confirm":    "Delete all messages with %s?",
		"chat.copied":            "Copied",
		"chat.token_copied":      "Encrypted token copied to clipboard.\nSend it to your contact via any channel.",
		"chat.encrypted":         "Encrypted",
		"chat.file_saved":        "File saved:\n%s\n\nPath copied to clipboard.",
		"chat.err_select":        "select a contact first",
		"chat.err_clipboard":     "clipboard is empty",
		"chat.image_unavailable": "📎 Image (unavailable)",
		"chat.image_label":       "📎 Image",

		// ── Home screen ───────────────────────────────────────────────────────
		"home.link_placeholder": "Paste VK or Telemost call link…",
		"home.paste_btn":        "Paste",
		"home.link_card":        "Call link",
		"home.mode_card":        "Mode",
		"home.enc_card":         "Encryption",
		"home.vk_caller_card":   "VK — Caller",
		"home.vk_receiver_card": "VK — Receiver",
		"home.contact_x25519":   "Contact (X25519):",
		"home.contact_rsa":      "Contact (RSA key):",
		"home.receiver_code":    "Receiver code:",
		"home.listen_port":      "Listen port (default 7000)",
		"home.start_btn":        "  Start call  ",
		"home.err_no_link":      "paste a call link first",
		"home.err_no_x25519":    "no X25519 key pair — generate one in Keys tab first",
		"home.err_no_rsa":       "no RSA key pair — generate one in Keys tab first",
		"home.err_select_rsa":   "select a contact whose RSA key to use",
		"home.err_no_contact":   "contact not found",

		// ── Keys screen ───────────────────────────────────────────────────────
		"keys.x25519_card":            "X25519 — Telemost calls",
		"keys.rsa_card":               "RSA-4096 — VK calls",
		"keys.contacts":               "Contacts:",
		"keys.key_present":            "Key present",
		"keys.no_key":                 "No key — generate one below",
		"keys.fingerprint":            "Fingerprint:\n",
		"keys.generating":             "Generating…",
		"keys.gen_x25519_btn":         "Generate X25519 key",
		"keys.copy_pub_btn":           "Copy public key",
		"keys.gen_rsa_btn":            "Generate RSA-4096 key",
		"keys.add_contact_btn":        "Add contact",
		"keys.delete_btn":             "Delete",
		"keys.done":                   "Done",
		"keys.copied":                 "Copied",
		"keys.x25519_gen_new":         "Generate a new X25519 key pair?\nShare the public key with each contact.",
		"keys.x25519_gen_replace":     "Replace X25519 key pair?\nThis will break existing shared keys with all contacts.",
		"keys.x25519_done":            "X25519 key pair generated.\nShare your public key with contacts.",
		"keys.x25519_copied":          "X25519 public key copied.\nShare it with your Telemost contacts.",
		"keys.rsa_gen_new":            "Generate a new RSA-4096 key pair?\nThis takes a few seconds.",
		"keys.rsa_gen_replace":        "Replace RSA-4096 key pair?\nVK contacts with your old key won't be able to reach you.",
		"keys.rsa_done":               "New RSA-4096 key pair generated and saved.",
		"keys.rsa_copied":             "RSA public key copied.",
		"keys.add_dlg_name":           "Name:",
		"keys.add_dlg_key":            "Key:",
		"keys.paste_key_btn":          "Paste key",
		"keys.add_title":              "Add contact",
		"keys.add_confirm":            "Add",
		"keys.add_cancel":             "Cancel",
		"keys.err_name_key":           "name and key are required",
		"keys.no_selection_title":     "No selection",
		"keys.no_selection_msg":       "Select a contact first.",
		"keys.delete_contact_title":   "Delete contact",
		"keys.delete_contact_confirm": "Delete %s?",
		"keys.x25519_key_placeholder": "Paste their X25519 public key (base64) here",
		"keys.rsa_key_placeholder":    "Paste their RSA public key PEM here",

		// ── Call screen ───────────────────────────────────────────────────────
		"call.connecting":    "Connecting…",
		"call.waiting":       "Waiting for caller…",
		"call.handshaking":   "Establishing secure channel…",
		"call.streaming":     "Call in progress",
		"call.ended":         "Call ended",
		"call.error":         "Error",
		"call.mute":          "Mute",
		"call.unmute":        "Unmute — tap to mute",
		"call.hangup":        "  Hang up  ",
		"call.close":         "Close",
		"call.copy_code":     "Copy code",
		"call.your_code":     "Your code",
		"call.plain":         "Plain",
		"call.encrypted":     "Encrypted (AES-256)",
		"call.caller":        "Caller",
		"call.receiver":      "Receiver",
		"call.enc_note":      "Note: encrypted audio only works between two instances of this app",
		"call.mic_unavail":   "⚠ Microphone unavailable — sending silence",
		"call.mic_err_title": "Microphone access denied",
		"call.mic_err_msg":   "If it's a permissions issue, open:\nSettings → Apps → rknshit-phone → Permissions → Microphone → Allow\n\nThen restart the app and call again.",

		// ── Stego screen ──────────────────────────────────────────────────────
		"stego.key_label":          "**Encryption key (X25519 contact)**",
		"stego.encode_header":      "### Encode — hide message in PNG",
		"stego.decode_header":      "### Decode — extract from PNG",
		"stego.pick_src":           "Choose source PNG…",
		"stego.no_src":             "No image selected",
		"stego.msg_placeholder":    "Message to hide in image…",
		"stego.encode_btn":         "Encode & save output PNG…",
		"stego.pick_dec":           "Choose stego PNG…",
		"stego.no_dec":             "No image selected",
		"stego.decode_btn":         "Decode hidden message",
		"stego.result_placeholder": "Extracted message will appear here…",
		"stego.copy_result":        "Copy extracted message",
		"stego.err_no_src":         "choose a source PNG first",
		"stego.err_no_msg":         "message is empty",
		"stego.err_no_dec":         "choose a stego PNG first",
		"stego.done_plain":         "plaintext",
		"stego.done_enc":           "AES-256-GCM encrypted",
		"stego.done_msg":           "Message hidden (%s).\nFile saved.",
	},
	langRU: {
		// ── Tabs ──────────────────────────────────────────────────────────────
		"tab.call":     "Звонок",
		"tab.messages": "Чат",
		"tab.stego":    "Стего",
		"tab.keys":     "Ключи",

		// ── Language toggle ───────────────────────────────────────────────────
		"lang.label":     "Язык",
		"lang.switch_to": "EN",

		// ── App / call screen header ──────────────────────────────────────────
		"app.active_call": "Активный звонок",

		// ── Chat screen ───────────────────────────────────────────────────────
		"chat.to":                "Кому:",
		"chat.select_contact":    "Выбрать контакт…",
		"chat.delete_btn":        "Удалить историю",
		"chat.photo_btn":         "Фото",
		"chat.receive_photo":     "Получить фото",
		"chat.type_msg":          "Введите сообщение…",
		"chat.paste_decrypt":     "Вставить и расшифровать",
		"chat.delete_title":      "Удалить историю",
		"chat.delete_confirm":    "Удалить все сообщения с %s?",
		"chat.copied":            "Скопировано",
		"chat.token_copied":      "Зашифрованный токен скопирован в буфер обмена.\nОтправьте его контакту по любому каналу.",
		"chat.encrypted":         "Зашифровано",
		"chat.file_saved":        "Файл сохранён:\n%s\n\nПуть скопирован в буфер обмена.",
		"chat.err_select":        "сначала выберите контакт",
		"chat.err_clipboard":     "буфер обмена пуст",
		"chat.image_unavailable": "📎 Изображение (недоступно)",
		"chat.image_label":       "📎 Изображение",

		// ── Home screen ───────────────────────────────────────────────────────
		"home.link_placeholder": "Вставить ссылку на звонок VK или Telemost…",
		"home.paste_btn":        "Вставить",
		"home.link_card":        "Ссылка на звонок",
		"home.mode_card":        "Режим",
		"home.enc_card":         "Шифрование",
		"home.vk_caller_card":   "VK — Звонящий",
		"home.vk_receiver_card": "VK — Получатель",
		"home.contact_x25519":   "Контакт (X25519):",
		"home.contact_rsa":      "Контакт (RSA ключ):",
		"home.receiver_code":    "Код получателя:",
		"home.listen_port":      "Порт для прослушивания (по умолчанию 7000)",
		"home.start_btn":        "  Начать звонок  ",
		"home.err_no_link":      "вставьте ссылку на звонок",
		"home.err_no_x25519":    "нет X25519 ключевой пары — создайте её во вкладке Ключи",
		"home.err_no_rsa":       "нет RSA ключевой пары — создайте её во вкладке Ключи",
		"home.err_select_rsa":   "выберите контакт с RSA ключом",
		"home.err_no_contact":   "контакт не найден",

		// ── Keys screen ───────────────────────────────────────────────────────
		"keys.x25519_card":            "X25519 — Звонки Telemost",
		"keys.rsa_card":               "RSA-4096 — Звонки VK",
		"keys.contacts":               "Контакты:",
		"keys.key_present":            "Ключ присутствует",
		"keys.no_key":                 "Нет ключа — создайте его ниже",
		"keys.fingerprint":            "Отпечаток:\n",
		"keys.generating":             "Создание…",
		"keys.gen_x25519_btn":         "Создать X25519 ключ",
		"keys.copy_pub_btn":           "Скопировать публичный ключ",
		"keys.gen_rsa_btn":            "Создать RSA-4096 ключ",
		"keys.add_contact_btn":        "Добавить контакт",
		"keys.delete_btn":             "Удалить",
		"keys.done":                   "Готово",
		"keys.copied":                 "Скопировано",
		"keys.x25519_gen_new":         "Создать новую пару X25519 ключей?\nПоделитесь публичным ключом с каждым контактом.",
		"keys.x25519_gen_replace":     "Заменить пару X25519 ключей?\nЭто сломает существующие общие ключи со всеми контактами.",
		"keys.x25519_done":            "Пара X25519 ключей создана.\nПоделитесь публичным ключом с контактами.",
		"keys.x25519_copied":          "X25519 публичный ключ скопирован.\nПоделитесь им с контактами Telemost.",
		"keys.rsa_gen_new":            "Создать новую пару RSA-4096 ключей?\nЭто займёт несколько секунд.",
		"keys.rsa_gen_replace":        "Заменить пару RSA-4096 ключей?\nVK контакты со старым ключом не смогут вас найти.",
		"keys.rsa_done":               "Новая пара RSA-4096 ключей создана и сохранена.",
		"keys.rsa_copied":             "RSA публичный ключ скопирован.",
		"keys.add_dlg_name":           "Имя:",
		"keys.add_dlg_key":            "Ключ:",
		"keys.paste_key_btn":          "Вставить ключ",
		"keys.add_title":              "Добавить контакт",
		"keys.add_confirm":            "Добавить",
		"keys.add_cancel":             "Отмена",
		"keys.err_name_key":           "имя и ключ обязательны",
		"keys.no_selection_title":     "Нет выбора",
		"keys.no_selection_msg":       "Сначала выберите контакт.",
		"keys.delete_contact_title":   "Удалить контакт",
		"keys.delete_contact_confirm": "Удалить %s?",
		"keys.x25519_key_placeholder": "Вставьте их X25519 публичный ключ (base64) здесь",
		"keys.rsa_key_placeholder":    "Вставьте их RSA публичный ключ PEM здесь",

		// ── Call screen ───────────────────────────────────────────────────────
		"call.connecting":    "Подключение…",
		"call.waiting":       "Ожидание звонящего…",
		"call.handshaking":   "Установка защищённого канала…",
		"call.streaming":     "Звонок в процессе",
		"call.ended":         "Звонок завершён",
		"call.error":         "Ошибка",
		"call.mute":          "Отключить микрофон",
		"call.unmute":        "Включить микрофон",
		"call.hangup":        "  Завершить  ",
		"call.close":         "Закрыть",
		"call.copy_code":     "Скопировать код",
		"call.your_code":     "Ваш код",
		"call.plain":         "Открытый",
		"call.encrypted":     "Зашифрован (AES-256)",
		"call.caller":        "Звонящий",
		"call.receiver":      "Получатель",
		"call.enc_note":      "Примечание: зашифрованный звук работает только между двумя экземплярами этого приложения",
		"call.mic_unavail":   "⚠ Микрофон недоступен — отправляется тишина",
		"call.mic_err_title": "Нет доступа к микрофону",
		"call.mic_err_msg":   "Если проблема в разрешении — откройте:\nНастройки → Приложения → rknshit-phone → Разрешения → Микрофон → Разрешить\n\nЗатем перезапустите приложение и позвоните снова.",

		// ── Stego screen ──────────────────────────────────────────────────────
		"stego.key_label":          "**Ключ шифрования (X25519 контакт)**",
		"stego.encode_header":      "### Кодирование — спрятать сообщение в PNG",
		"stego.decode_header":      "### Декодирование — извлечь из PNG",
		"stego.pick_src":           "Выбрать PNG…",
		"stego.no_src":             "Изображение не выбрано",
		"stego.msg_placeholder":    "Сообщение для скрытия в изображении…",
		"stego.encode_btn":         "Закодировать и сохранить PNG…",
		"stego.pick_dec":           "Выбрать стего PNG…",
		"stego.no_dec":             "Изображение не выбрано",
		"stego.decode_btn":         "Расшифровать сообщение",
		"stego.result_placeholder": "Извлечённое сообщение появится здесь…",
		"stego.copy_result":        "Скопировать сообщение",
		"stego.err_no_src":         "сначала выберите исходный PNG",
		"stego.err_no_msg":         "сообщение пусто",
		"stego.err_no_dec":         "сначала выберите стего PNG",
		"stego.done_plain":         "открытый текст",
		"stego.done_enc":           "AES-256-GCM зашифрован",
		"stego.done_msg":           "Сообщение скрыто (%s).\nФайл сохранён.",
	},
}
