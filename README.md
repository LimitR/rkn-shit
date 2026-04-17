<p align="center">
  <img src="cmd/Icon.png" width="96" alt="rknshit-phone icon"/>
</p>

<h1 align="center">rknshit-phone</h1>

<p align="center">
  Covert encrypted voice communication over existing platforms &nbsp;·&nbsp;
  Скрытая зашифрованная голосовая связь через популярные платформы
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white" alt="Go"/>
  <img src="https://img.shields.io/badge/Android-arm64-3DDC84?logo=android&logoColor=white" alt="Android"/>
  <img src="https://img.shields.io/badge/Linux-desktop-FCC624?logo=linux&logoColor=black" alt="Linux"/>
  <img src="https://img.shields.io/badge/Fyne-v2.7-41BDF5" alt="Fyne"/>
</p>

---

<table align="center">
  <tr>
    <td align="center"><img src=".github/call.png" width="180" alt="Call screen"/><br/><sub>Звонок / Call</sub></td>
    <td align="center"><img src=".github/messages.png" width="180" alt="Messages screen"/><br/><sub>Чат / Messages</sub></td>
    <td align="center"><img src=".github/stego.png" width="180" alt="Stego screen"/><br/><sub>Стего / Stego</sub></td>
    <td align="center"><img src=".github/keys.png" width="180" alt="Keys screen"/><br/><sub>Ключи / Keys</sub></td>
  </tr>
</table>

---

<details open>
<summary><b>🇷🇺 Русский</b></summary>

## О проекте

**rknshit-phone** — мобильное и десктопное приложение для зашифрованных голосовых звонков, которое работает поверх двух транспортных каналов:

| Транспорт | Как работает |
|-----------|-------------|
| **Yandex Telemost** (WebRTC) | Полноценный WebRTC-участник конференции. Голос передаётся как стандартный Opus-аудиопоток. Опциональное E2E-шифрование через X25519 ECDH + AES-256-GCM. |
| **VK TURN** (стеганография) | Зашифрованный G.711 μ-law аудиопоток встраивается в младшие биты PCM-носителя. Снаружи — обычный голосовой RTP-трафик. Сессионный ключ передаётся через RSA-4096 OAEP. |

Приложение написано на Go с графическим интерфейсом на [Fyne](https://fyne.io). На Android используется нативный AAudio (NDK) для записи микрофона и Opus для кодирования голоса.

## Возможности

- Голосовые звонки через Yandex Telemost с необязательным сквозным шифрованием
- Голосовые звонки через VK TURN со стеганографическим сокрытием данных
- Зашифрованный чат (SQLite + AES)
- Управление RSA-4096 ключами (генерация, импорт/экспорт контактов)
- Управление X25519 ключами (X25519 ECDH для Telemost)
- Стеганографические инструменты (LSB-встраивание в PCM)
- Авторереконнект при потере соединения
- Аппаратное шумоподавление и AEC через AAudio `VOICE_COMMUNICATION` preset (Android 9+)

## Требования к сборке

| Инструмент | Версия |
|------------|--------|
| Go | ≥ 1.21 |
| [Fyne CLI](https://docs.fyne.io/started/cli.html) | ≥ 2.7 |
| Android NDK | r25c+ (путь через `$ANDROID_NDK_HOME`) |
| [Task](https://taskfile.dev) | ≥ 3 |
| `apksigner` | из Android SDK build-tools |
| `opus` dev-библиотека | для Linux-сборки (`libopus-dev`) |

### Android (arm64)

```bash
# Клонировать репозиторий
git clone https://github.com/your-user/rknshit-phone.git
cd rknshit-phone

# Собрать и подписать APK (требуется keystore rknshit-release.keystore)
task build

# Установить на устройство
adb install -r cmd/rknshit_phone_vXX.apk
```

Сборка использует `fyne package --target android/arm64`. NDK-заглушка `libaaudio.so` для API 26 уже включена в репозиторий (`internal/audio/libs/android/arm64/`).

> **Keystore:** файл `rknshit-release.keystore` не включён в репозиторий (исключён `.gitignore`). Создайте свой:
> ```bash
> keytool -genkeypair -v -keystore rknshit-release.keystore \
>         -alias rknshit -keyalg RSA -keysize 2048 -validity 10000
> ```
> Затем обновите пароли в `Taskfile.yml`.

### Linux (desktop)

```bash
go run ./cmd
```

Требуется `libopus-dev` и `portaudio19-dev`:
```bash
sudo apt install libopus-dev portaudio19-dev
```

## Структура проекта

```
cmd/                    # Точка входа + ресурсы Android (Icon, FyneApp.toml, AndroidManifest)
internal/
  audio/
    mic_android.c       # AAudio-запись микрофона (48 kHz, mono, VOICE_COMMUNICATION)
    pcm_android.go      # CGo-мост: OpenMicrophone / OpenSpeaker (Android)
    pcm_desktop.go      # PortAudio (Linux)
    opus_android.go     # Opus encoder/decoder через NDK (Android)
    opus_desktop.go     # Opus encoder/decoder через системный libopus (Linux)
    audio.go            # Общие константы, CovertFrame, LSB-стеганография
    codec.go            # G.711 μ-law + ресемплер 8↔48 kHz
    sender.go           # TURN/RTP отправитель (VK-путь)
    receiver.go         # TURN/RTP получатель (VK-путь)
    session.go          # RSA-4096 OAEP сессионные ключи + AES-256-GCM
    connector/
      telemost/
        webrtc.go       # Pion WebRTC: publisher + subscriber PC, ICE, SDP
        telemost.go     # HTTP/WS API Yandex Telemost
  call/
    call.go             # Главный цикл звонка: WebRTC + TURN маршруты
  keys/                 # RSA + X25519 генерация, хранение, ECDH
  chat/                 # Зашифрованный чат (SQLite)
  stego/                # Вспомогательные стего-утилиты
ui/                     # Fyne-экраны (главный, звонок, чат, ключи, стего)
Taskfile.yml            # Задачи сборки: build, verify-permissions
```

## Безопасность

- **Telemost:** шифрование опционально. Без ключей звонок работает как обычный WebRTC-аудиострим через сервера Yandex. С ключом — поверх накладывается AES-256-GCM с ключом из X25519 ECDH.
- **VK TURN:** шифрование обязательно. Полезная нагрузка всегда зашифрована AES-256-GCM. Стеганография скрывает сам факт передачи — внешне это обычный аудиозвонок.
- Приватные ключи хранятся только на устройстве (в `/data/data/<app-id>/` на Android).

</details>

---

<details>
<summary><b>🇬🇧 English</b></summary>

## About

**rknshit-phone** is a mobile and desktop application for encrypted voice calls that runs on top of two transport channels:

| Transport | How it works |
|-----------|-------------|
| **Yandex Telemost** (WebRTC) | Joins a Telemost conference as a real WebRTC participant. Voice is sent as a standard Opus audio track. Optional E2E encryption via X25519 ECDH + AES-256-GCM. |
| **VK TURN** (steganography) | Encrypted G.711 μ-law audio is embedded into the least-significant bits of a PCM carrier stream. From outside it looks like a normal voice RTP call. Session key is bootstrapped via RSA-4096 OAEP. |

Built in Go with a [Fyne](https://fyne.io) GUI. On Android, native AAudio (NDK) is used for microphone recording and Opus for voice encoding.

## Features

- Voice calls over Yandex Telemost with optional end-to-end encryption
- Voice calls over VK TURN with steganographic data hiding
- Encrypted chat (SQLite + AES)
- RSA-4096 key management (generate, import/export contacts)
- X25519 key management (ECDH for Telemost encryption)
- Steganography tools (LSB embedding in PCM)
- Auto-reconnect on connection loss
- Hardware AEC, noise suppression and AGC via AAudio `VOICE_COMMUNICATION` preset (Android 9+)

## Build Requirements

| Tool | Version |
|------|---------|
| Go | ≥ 1.21 |
| [Fyne CLI](https://docs.fyne.io/started/cli.html) | ≥ 2.7 |
| Android NDK | r25c+ (set `$ANDROID_NDK_HOME`) |
| [Task](https://taskfile.dev) | ≥ 3 |
| `apksigner` | from Android SDK build-tools |
| `opus` dev library | for Linux builds (`libopus-dev`) |

### Android (arm64)

```bash
# Clone the repository
git clone https://github.com/your-user/rknshit-phone.git
cd rknshit-phone

# Build and sign the APK (requires rknshit-release.keystore)
task build

# Install to device
adb install -r cmd/rknshit_phone_vXX.apk
```

The build uses `fyne package --target android/arm64`. The NDK stub `libaaudio.so` for API 26 is already included in the repo (`internal/audio/libs/android/arm64/`).

> **Keystore:** `rknshit-release.keystore` is not included in the repository (excluded by `.gitignore`). Create your own:
> ```bash
> keytool -genkeypair -v -keystore rknshit-release.keystore \
>         -alias rknshit -keyalg RSA -keysize 2048 -validity 10000
> ```
> Then update the passwords in `Taskfile.yml`.

### Linux (desktop)

```bash
go run ./cmd
```

Requires `libopus-dev` and `portaudio19-dev`:
```bash
sudo apt install libopus-dev portaudio19-dev
```

## Project Structure

```
cmd/                    # Entry point + Android resources (Icon, FyneApp.toml, AndroidManifest)
internal/
  audio/
    mic_android.c       # AAudio microphone recording (48 kHz, mono, VOICE_COMMUNICATION)
    pcm_android.go      # CGo bridge: OpenMicrophone / OpenSpeaker (Android)
    pcm_desktop.go      # PortAudio (Linux)
    opus_android.go     # Opus encoder/decoder via NDK (Android)
    opus_desktop.go     # Opus encoder/decoder via system libopus (Linux)
    audio.go            # Shared constants, CovertFrame, LSB steganography
    codec.go            # G.711 μ-law codec + 8↔48 kHz resampler
    sender.go           # TURN/RTP sender (VK path)
    receiver.go         # TURN/RTP receiver (VK path)
    session.go          # RSA-4096 OAEP session keys + AES-256-GCM
    connector/
      telemost/
        webrtc.go       # Pion WebRTC: publisher + subscriber PC, ICE, SDP
        telemost.go     # Yandex Telemost HTTP/WS API
  call/
    call.go             # Main call loop: WebRTC + TURN routes
  keys/                 # RSA + X25519 generation, storage, ECDH
  chat/                 # Encrypted chat (SQLite)
  stego/                # Steganography helpers
ui/                     # Fyne screens (home, call, chat, keys, stego)
Taskfile.yml            # Build tasks: build, verify-permissions
```

## Security Notes

- **Telemost:** encryption is optional. Without keys the call is a plain WebRTC audio stream through Yandex servers. With a key, every Opus frame is wrapped with AES-256-GCM using a key derived via X25519 ECDH.
- **VK TURN:** encryption is mandatory. The payload is always AES-256-GCM encrypted. Steganography hides the fact of transmission — externally it appears as a normal audio call.
- Private keys are stored only on the device (`/data/data/<app-id>/` on Android).

</details>

---

<p align="center">
  <sub>Built with Go · Fyne · Pion WebRTC · Opus · AAudio</sub>
</p>
