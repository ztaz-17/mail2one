// Package smtp отправка писем и проверка SMTP-соединения.
//
// Модуль ничего не хранит: черновик и копия в Отправленные появляются
// отдельными шагами, когда это разрешено.
package smtp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"mail2one/internal/contracts"
)

const dialTimeout = 20 * time.Second

// Send отправляет готовое письмо через SMTP.
func Send(ctx context.Context, server contracts.ServerConfig, from string, to []string, raw []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	addr := net.JoinHostPort(server.Host, strconv.Itoa(server.Port))
	tlsConfig := &tls.Config{ServerName: server.Host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	var err error
	useStartTLS := strings.EqualFold(server.Security, "starttls")
	if useStartTLS {
		conn, err = (&net.Dialer{Timeout: dialTimeout}).Dial("tcp", addr)
	} else {
		conn, err = tls.DialWithDialer(&net.Dialer{Timeout: dialTimeout}, "tcp", addr, tlsConfig)
	}
	if err != nil {
		return fmt.Errorf("smtp: соединение с %s: %w", addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	}

	client, err := smtp.NewClient(conn, server.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp: приветствие: %w", err)
	}
	defer client.Close()

	if useStartTLS {
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("smtp: STARTTLS: %w", err)
		}
	}
	if ok, _ := client.Extension("AUTH"); ok {
		auth := smtp.PlainAuth("", server.User, server.Secret, server.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp: вход: %w", err)
		}
	}
	if err := client.Mail(from); err != nil {
		return fmt.Errorf("smtp: отправитель: %w", err)
	}
	for _, rcpt := range to {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("smtp: получатель %s: %w", rcpt, err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp: данные: %w", err)
	}
	if _, err := writer.Write(raw); err != nil {
		_ = writer.Close()
		return fmt.Errorf("smtp: запись письма: %w", err)
	}
	if err := writer.Close(); err != nil {
		return classifyDataCloseError(err)
	}
	// Сервер уже принял письмо (250 после точки). Ошибка QUIT означает лишь
	// проблему закрытия сессии, повторять отправку из-за неё нельзя.
	_ = client.Quit()
	return nil
}

// classifyDataCloseError различает отказ SMTP на финальной точке (письмо
// точно не принято) и обрыв связи после отправки точки (результат неизвестен).
func classifyDataCloseError(err error) error {
	var protoErr *textproto.Error
	if errors.As(err, &protoErr) {
		return fmt.Errorf("smtp: завершение письма: %w", err)
	}
	return &contracts.AmbiguousSendError{Err: fmt.Errorf("smtp: завершение письма: %w", err)}
}

// Check проверяет соединение и вход в SMTP без отправки письма.
func Check(ctx context.Context, server contracts.ServerConfig) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	addr := net.JoinHostPort(server.Host, strconv.Itoa(server.Port))
	tlsConfig := &tls.Config{ServerName: server.Host, MinVersion: tls.VersionTLS12}
	useStartTLS := strings.EqualFold(server.Security, "starttls")
	var (
		conn net.Conn
		err  error
	)
	if useStartTLS {
		conn, err = (&net.Dialer{Timeout: dialTimeout}).Dial("tcp", addr)
	} else {
		conn, err = tls.DialWithDialer(&net.Dialer{Timeout: dialTimeout}, "tcp", addr, tlsConfig)
	}
	if err != nil {
		return fmt.Errorf("smtp: соединение с %s: %w", addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
	}
	client, err := smtp.NewClient(conn, server.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp: приветствие: %w", err)
	}
	defer client.Close()
	if useStartTLS {
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("smtp: STARTTLS: %w", err)
		}
	}
	if ok, _ := client.Extension("AUTH"); ok {
		auth := smtp.PlainAuth("", server.User, server.Secret, server.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp: вход: %w", err)
		}
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("smtp: завершение сессии: %w", err)
	}
	return nil
}
