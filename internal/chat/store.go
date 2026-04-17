// Package chat provides encrypted message storage and crypto helpers.
//
// Messages are persisted in a SQLite database (one DB file per data directory).
// Encryption uses the same X25519 ECDH or RSA keys managed by the keys package.
package chat

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // register "sqlite" driver
)

// Direction indicates who sent the message.
type Direction string

const (
	Sent     Direction = "sent"
	Received Direction = "received"
)

// Kind identifies the message content type.
type Kind string

const (
	KindText  Kind = "text"
	KindImage Kind = "image"
)

// Message is one chat message.
type Message struct {
	ID        int64
	Contact   string
	Direction Direction
	Timestamp time.Time
	Plaintext string // display text; "📎 Image" for image messages
	Token     string // encrypted base64 token (text path); empty for image messages
	Kind      Kind   // "text" or "image"
	MediaPath string // absolute path to the decrypted PNG on disk (image messages only)
}

// Store is a SQLite-backed message store.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the message database in dataDir.
func Open(dataDir string) (*Store, error) {
	path := filepath.Join(dataDir, "messages.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("chat: open db: %w", err)
	}
	if err := migrate(db); err != nil {
		db.Close() //nolint:errcheck
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// Save persists a message.
func (s *Store) Save(m Message) error {
	if m.Kind == "" {
		m.Kind = KindText
	}
	_, err := s.db.Exec(
		`INSERT INTO messages (contact, direction, ts, plaintext, token, kind, media_path)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		m.Contact, string(m.Direction), m.Timestamp.Unix(),
		m.Plaintext, m.Token, string(m.Kind), m.MediaPath,
	)
	if err != nil {
		return fmt.Errorf("chat: save: %w", err)
	}
	return nil
}

// Load returns all messages for a contact, oldest first.
func (s *Store) Load(contact string) ([]Message, error) {
	rows, err := s.db.Query(
		`SELECT id, contact, direction, ts, plaintext, token, kind, media_path
		 FROM messages WHERE contact = ? ORDER BY ts ASC, id ASC`,
		contact,
	)
	if err != nil {
		return nil, fmt.Errorf("chat: load: %w", err)
	}
	defer rows.Close()

	var msgs []Message
	for rows.Next() {
		var m Message
		var ts int64
		var dir, kind string
		if err := rows.Scan(&m.ID, &m.Contact, &dir, &ts, &m.Plaintext, &m.Token, &kind, &m.MediaPath); err != nil {
			return nil, fmt.Errorf("chat: scan: %w", err)
		}
		m.Direction = Direction(dir)
		m.Timestamp = time.Unix(ts, 0)
		if kind == "" {
			kind = "text"
		}
		m.Kind = Kind(kind)
		msgs = append(msgs, m)
	}
	return msgs, rows.Err()
}

// AllContacts returns all contact names that have at least one message.
func (s *Store) AllContacts() ([]string, error) {
	rows, err := s.db.Query(
		`SELECT DISTINCT contact FROM messages ORDER BY contact ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("chat: contacts: %w", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// MediaPaths returns the local file paths of all image messages for a contact.
// Used by the UI to remove files from disk before deleting the DB records.
func (s *Store) MediaPaths(contact string) ([]string, error) {
	rows, err := s.db.Query(
		`SELECT media_path FROM messages
		 WHERE contact = ? AND kind = 'image' AND media_path != ''`,
		contact,
	)
	if err != nil {
		return nil, fmt.Errorf("chat: media paths: %w", err)
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, rows.Err()
}

// DeleteContact deletes all messages for a contact.
func (s *Store) DeleteContact(contact string) error {
	_, err := s.db.Exec(`DELETE FROM messages WHERE contact = ?`, contact)
	return err
}

// ── schema ────────────────────────────────────────────────────────────────────

func migrate(db *sql.DB) error {
	// Base table (original schema — idempotent).
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS messages (
			id        INTEGER PRIMARY KEY AUTOINCREMENT,
			contact   TEXT    NOT NULL,
			direction TEXT    NOT NULL,
			ts        INTEGER NOT NULL,
			plaintext TEXT    NOT NULL,
			token     TEXT    NOT NULL DEFAULT ''
		);
		CREATE INDEX IF NOT EXISTS idx_messages_contact ON messages(contact, ts);
	`)
	if err != nil {
		return fmt.Errorf("chat: migrate: %w", err)
	}
	// Add new columns if they don't exist yet (idempotent — duplicate column errors are ignored).
	for _, col := range []string{
		"kind       TEXT NOT NULL DEFAULT 'text'",
		"media_path TEXT NOT NULL DEFAULT ''",
	} {
		if _, err := db.Exec(`ALTER TABLE messages ADD COLUMN ` + col); err != nil {
			if !strings.Contains(err.Error(), "duplicate column") {
				return fmt.Errorf("chat: migrate add column: %w", err)
			}
		}
	}
	return nil
}
