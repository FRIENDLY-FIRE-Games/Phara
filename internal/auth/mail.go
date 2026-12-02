package auth

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"time"
)

type SMTP struct {
	Address, From, Username, Password, Mode string
}

func (m SMTP) Validate() error {
	host, port, err := net.SplitHostPort(m.Address)
	if err != nil || host == "" || port == "" {
		return errors.New("PHARA_SMTP_ADDRESS must be host:port")
	}
	if _, err := address(m.From); err != nil {
		return errors.New("PHARA_SMTP_FROM must be a single email address")
	}
	switch m.Mode {
	case "starttls", "implicit":
	case "loopback":
		if !loopbackHost(host) || m.Username != "" || m.Password != "" {
			return errors.New("unencrypted SMTP is available only on loopback without credentials")
		}
	default:
		return errors.New("PHARA_SMTP_MODE must be starttls, implicit or loopback")
	}
	if (m.Username == "") != (m.Password == "") {
		return errors.New("set both PHARA_SMTP_USER and PHARA_SMTP_PASSWORD for SMTP authentication")
	}
	return nil
}

func (m SMTP) SendActivation(ctx context.Context, recipient, link string, administrator bool) error {
	subject := "Подтверждение адреса в Phara"
	instruction := "Откройте ссылку, чтобы подтвердить адрес и задать пароль."
	if administrator {
		subject = "Активация администратора Phara"
		instruction = "Откройте ссылку, чтобы задать пароль и настроить приложение-аутентификатор."
	}
	return m.sendLink(ctx, recipient, link, subject, instruction, "24 часа")
}

func (m SMTP) sendPasswordReset(ctx context.Context, recipient, link string) error {
	return m.sendLink(ctx, recipient, link, "Сброс пароля Phara", "Откройте ссылку, чтобы задать новый пароль. Если вы не запрашивали сброс, оставьте письмо без ответа.", "30 минут")
}

func (m SMTP) SendTOTPRecovery(ctx context.Context, recipient, link string) error {
	return m.sendLink(ctx, recipient, link, "Восстановление TOTP в Phara", "Оператор Phara запустил восстановление второго фактора. Откройте ссылку, введите действующий пароль и настройте новый аутентификатор.", "30 минут")
}

func (m SMTP) sendLink(ctx context.Context, recipient, link, subject, instruction, duration string) error {
	if err := m.Validate(); err != nil {
		return err
	}
	recipient, err := address(recipient)
	if err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(m.Address)
	from, _ := address(m.From)
	dialer := net.Dialer{Timeout: 5 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", m.Address)
	if err != nil {
		return err
	}
	defer raw.Close()
	if err := raw.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return err
	}
	options := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	var connection net.Conn = raw
	if m.Mode == "implicit" {
		secure := tls.Client(raw, options)
		if err := secure.HandshakeContext(ctx); err != nil {
			return err
		}
		connection = secure
	}
	client, err := smtp.NewClient(connection, host)
	if err != nil {
		return err
	}
	defer client.Close()
	if m.Mode == "starttls" {
		if err := client.StartTLS(options); err != nil {
			return err
		}
	}
	if m.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", m.Username, m.Password, host)); err != nil {
			return err
		}
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(recipient); err != nil {
		return err
	}
	message, err := client.Data()
	if err != nil {
		return err
	}
	subject = mime.BEncoding.Encode("UTF-8", subject)
	_, err = fmt.Fprintf(message, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", from, recipient, subject)
	if err != nil {
		return err
	}
	text := quotedprintable.NewWriter(message)
	_, err = io.WriteString(text, instruction+"\r\n\r\n"+
		link+"\r\n\r\nСсылка действует "+duration+" и используется один раз.\r\n")
	if err = errors.Join(err, text.Close()); err != nil {
		return err
	}
	return message.Close()
}
