// Package mailer sends plain-text email over SMTP. In development the Log
// sender writes messages to the server log instead of delivering them.
package mailer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
)

// Message is a plain-text email.
type Message struct {
	To      string
	ReplyTo string
	Subject string
	Body    string
}

// Config holds the SMTP settings for the SMTP sender.
type Config struct {
	Host     string
	Port     int
	From     string
	Username string
	Password string
}

// SMTP delivers messages through an SMTP server. *SMTP satisfies the web
// app's emailSender interface.
type SMTP struct {
	cfg Config
}

// NewSMTP returns an SMTP sender for cfg.
func NewSMTP(cfg Config) *SMTP {
	return &SMTP{cfg: cfg}
}

// Send formats msg as a plain-text email and submits it over SMTP. Note that
// net/smtp.SendMail ignores ctx after the initial check and does not support
// implicit TLS on port 465.
func (s *SMTP) Send(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	from, err := mail.ParseAddress(s.cfg.From)
	if err != nil {
		return fmt.Errorf("parse from address: %w", err)
	}
	to, err := mail.ParseAddress(msg.To)
	if err != nil {
		return fmt.Errorf("parse to address: %w", err)
	}
	data, err := formatMessage(from, to, msg)
	if err != nil {
		return err
	}

	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	var auth smtp.Auth
	if s.cfg.Username != "" {
		auth = smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
	}
	if err := smtp.SendMail(addr, auth, from.Address, []string{to.Address}, data); err != nil {
		return fmt.Errorf("send mail: %w", err)
	}
	return nil
}

// formatMessage builds RFC 5322 headers plus the plain-text body. Header
// fields are validated here so untrusted input cannot inject extra headers.
func formatMessage(from, to *mail.Address, msg Message) ([]byte, error) {
	if strings.ContainsAny(msg.Subject, "\r\n") {
		return nil, errors.New("subject must not contain line breaks")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", from.String())
	fmt.Fprintf(&b, "To: %s\r\n", to.String())
	if msg.ReplyTo != "" {
		replyTo, err := mail.ParseAddress(msg.ReplyTo)
		if err != nil {
			return nil, fmt.Errorf("parse reply-to address: %w", err)
		}
		fmt.Fprintf(&b, "Reply-To: %s\r\n", replyTo.String())
	}
	fmt.Fprintf(&b, "Subject: %s\r\n", msg.Subject)
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")

	body := strings.ReplaceAll(msg.Body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	b.WriteString(body)

	return []byte(b.String()), nil
}

// Log writes messages to the server log without sending them. It is the
// development fallback when no SMTP host is configured.
type Log struct {
	From string
}

// NewLog returns a logging sender.
func NewLog(from string) *Log {
	return &Log{From: from}
}

// Send logs msg and reports success.
func (l *Log) Send(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	log.Printf("mailer: log-only from=%q to=%q reply-to=%q subject=%q\n%s",
		l.From, msg.To, msg.ReplyTo, msg.Subject, msg.Body)
	return nil
}
