// Command wmimport переносит ящик из прототипа прототипа в файл настройки mail2one.
//
// Читает базу прототипа только для чтения, расшифровывает сохранённый пароль
// ключом прототипа и пишет JSON для режима setup. Секреты не печатает.
package main

import (
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	_ "modernc.org/sqlite"
)

type server struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	User     string `json:"user"`
	Secret   string `json:"secret"`
}

type account struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	IMAP  server `json:"imap"`
	SMTP  server `json:"smtp"`
}

type setup struct {
	MasterPassword string  `json:"master_password"`
	Account        account `json:"account"`
}

func main() {
	dbPath := flag.String("db", "", "путь к webmail.db прототипа")
	keyPath := flag.String("key", "", "путь к secret.key прототипа")
	email := flag.String("email", "", "адрес ящика")
	password := flag.String("password", "", "мастер-пароль для mail2one")
	out := flag.String("out", "", "куда записать JSON настройки")
	all := flag.Bool("all", false, "выгрузить все ящики прототипа")
	flag.Parse()
	if *all {
		if *dbPath == "" || *keyPath == "" || *out == "" {
			fail("нужны -db, -key, -out")
		}
		importAll(*dbPath, *keyPath, *out)
		return
	}
	if *dbPath == "" || *keyPath == "" || *email == "" || *out == "" {
		fail("нужны -db, -key, -email, -out")
	}
	key, err := readKey(*keyPath)
	if err != nil {
		fail(err.Error())
	}
	box, err := newBox(key)
	if err != nil {
		fail(err.Error())
	}
	db, err := sql.Open("sqlite", "file:"+*dbPath+"?mode=ro")
	if err != nil {
		fail("открытие базы: " + err.Error())
	}
	defer db.Close()

	var (
		name                           string
		imapHost, imapUser, imapSecret string
		imapPort                       int
		imapSec                        string
		smtpHost, smtpUser, smtpSecret string
		smtpPort                       int
		smtpSec                        string
	)
	err = db.QueryRow(`SELECT name, imap_host, imap_port, imap_security, imap_user, imap_secret,
		smtp_host, smtp_port, smtp_security, smtp_user, smtp_secret FROM accounts WHERE email = ?`, *email).
		Scan(&name, &imapHost, &imapPort, &imapSec, &imapUser, &imapSecret,
			&smtpHost, &smtpPort, &smtpSec, &smtpUser, &smtpSecret)
	if errors.Is(err, sql.ErrNoRows) {
		fail("ящик " + *email + " не найден в базе прототипа")
	}
	if err != nil {
		fail("чтение ящика: " + err.Error())
	}
	imapPass, err := box.open(imapSecret)
	if err != nil {
		fail("расшифровка IMAP-пароля: " + err.Error())
	}
	smtpPass, err := box.open(smtpSecret)
	if err != nil {
		fail("расшифровка SMTP-пароля: " + err.Error())
	}
	cfg := setup{
		MasterPassword: *password,
		Account: account{
			Email: *email,
			Name:  name,
			IMAP:  server{Host: imapHost, Port: imapPort, Security: imapSec, User: imapUser, Secret: imapPass},
			SMTP:  server{Host: smtpHost, Port: smtpPort, Security: smtpSec, User: smtpUser, Secret: smtpPass},
		},
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		fail("json: " + err.Error())
	}
	if err := os.WriteFile(*out, raw, 0o600); err != nil {
		fail("запись файла: " + err.Error())
	}
	fmt.Printf("wmimport: %s (%s), пароль расшифрован, файл %s записан\n", *email, imapHost, *out)
}

// importAll выгружает все ящики прототипа с расшифрованными секретами.
func importAll(dbPath, keyPath, out string) {
	key, err := readKey(keyPath)
	if err != nil {
		fail(err.Error())
	}
	box, err := newBox(key)
	if err != nil {
		fail(err.Error())
	}
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		fail("открытие базы: " + err.Error())
	}
	defer db.Close()
	rows, err := db.Query(`SELECT email, name, imap_host, imap_port, imap_security, imap_user, imap_secret,
		smtp_host, smtp_port, smtp_security, smtp_user, smtp_secret FROM accounts ORDER BY id`)
	if err != nil {
		fail("чтение списка ящиков: " + err.Error())
	}
	defer rows.Close()
	var accounts []account
	for rows.Next() {
		var (
			email, name                    string
			imapHost, imapUser, imapSecret string
			imapPort                       int
			imapSec                        string
			smtpHost, smtpUser, smtpSecret string
			smtpPort                       int
			smtpSec                        string
		)
		if err := rows.Scan(&email, &name, &imapHost, &imapPort, &imapSec, &imapUser, &imapSecret,
			&smtpHost, &smtpPort, &smtpSec, &smtpUser, &smtpSecret); err != nil {
			fail("чтение ящика: " + err.Error())
		}
		imapPass, err := box.open(imapSecret)
		if err != nil {
			fail("расшифровка IMAP-пароля " + email + ": " + err.Error())
		}
		smtpPass, err := box.open(smtpSecret)
		if err != nil {
			fail("расшифровка SMTP-пароля " + email + ": " + err.Error())
		}
		accounts = append(accounts, account{
			Email: email, Name: name,
			IMAP: server{Host: imapHost, Port: imapPort, Security: imapSec, User: imapUser, Secret: imapPass},
			SMTP: server{Host: smtpHost, Port: smtpPort, Security: smtpSec, User: smtpUser, Secret: smtpPass},
		})
	}
	if err := rows.Err(); err != nil {
		fail("чтение ящиков: " + err.Error())
	}
	raw, err := json.MarshalIndent(map[string]any{"accounts": accounts}, "", "  ")
	if err != nil {
		fail("json: " + err.Error())
	}
	if err := os.WriteFile(out, raw, 0o600); err != nil {
		fail("запись файла: " + err.Error())
	}
	fmt.Printf("wmimport: выгружено ящиков %d, файл %s записан\n", len(accounts), out)
}

func readKey(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("ключ: %w", err)
	}
	s := strings.TrimSpace(string(raw))
	if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	if len(s) == 32 {
		return []byte(s), nil
	}
	return nil, errors.New("ключ: неизвестный формат")
}

type box struct{ aead cipher.AEAD }

func newBox(key []byte) (*box, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &box{aead: aead}, nil
}

func (b *box) open(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	ns := b.aead.NonceSize()
	if len(raw) < ns+b.aead.Overhead() {
		return "", errors.New("слишком короткий шифротекст")
	}
	plain, err := b.aead.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", errors.New("не удалось расшифровать (ключ изменился?)")
	}
	return string(plain), nil
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "wmimport:", msg)
	os.Exit(1)
}
