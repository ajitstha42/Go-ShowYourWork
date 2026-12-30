package mailer

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"testing"
	"time"
)

func startFakeSMTP(t *testing.T) (string, <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	bodies := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		reader := bufio.NewReader(conn)
		fmt.Fprint(conn, "220 localhost ESMTP\r\n")
		inData := false
		var data strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				if line == "." {
					inData = false
					bodies <- data.String()
					fmt.Fprint(conn, "250 OK\r\n")
					continue
				}
				if strings.HasPrefix(line, "..") {
					line = line[1:]
				}
				data.WriteString(line)
				data.WriteString("\n")
				continue
			}

			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				fmt.Fprint(conn, "250-localhost\r\n250 OK\r\n")
			case strings.HasPrefix(upper, "MAIL FROM"), strings.HasPrefix(upper, "RCPT TO"):
				fmt.Fprint(conn, "250 OK\r\n")
			case upper == "DATA":
				fmt.Fprint(conn, "354 End data with <CR><LF>.<CR><LF>\r\n")
				inData = true
			case upper == "QUIT":
				fmt.Fprint(conn, "221 Bye\r\n")
				return
			default:
				fmt.Fprint(conn, "250 OK\r\n")
			}
		}
	}()
	return ln.Addr().String(), bodies
}

func TestSMTPSend(t *testing.T) {
	addr, bodies := startFakeSMTP(t)
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}

	sender := NewSMTP(Config{Host: host, Port: port, From: "no-reply@example.com"})
	err = sender.Send(context.Background(), Message{
		To:      "ada@example.com",
		ReplyTo: "grace@example.com",
		Subject: "About Portfolio site",
		Body:    "Hello Ada,\n\nLine two.\n.Leading dot",
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	select {
	case body := <-bodies:
		for _, want := range []string{
			"From: <no-reply@example.com>",
			"To: <ada@example.com>",
			"Reply-To: <grace@example.com>",
			"Subject: About Portfolio site",
			"Content-Type: text/plain; charset=utf-8",
			"Hello Ada,",
			"Line two.",
			".Leading dot",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("message missing %q:\n%s", want, body)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SMTP message")
	}
}

func TestSMTPRejectsSubjectHeaderInjection(t *testing.T) {
	from := &mail.Address{Address: "no-reply@example.com"}
	to := &mail.Address{Address: "ada@example.com"}

	_, err := formatMessage(from, to, Message{
		Subject: "Hi\r\nBcc: evil@example.com",
		Body:    "hello",
	})
	if err == nil {
		t.Fatal("formatMessage: expected error for subject with line break")
	}
}

func TestSMTPRejectsBadAddresses(t *testing.T) {
	sender := NewSMTP(Config{Host: "127.0.0.1", Port: 1, From: "no-reply@example.com"})

	if err := sender.Send(context.Background(), Message{To: "not an address", Subject: "Hi"}); err == nil {
		t.Error("Send: expected error for malformed recipient")
	}
	if err := sender.Send(context.Background(), Message{To: "ada@example.com", ReplyTo: "bad\nBcc: x@y.z", Subject: "Hi"}); err == nil {
		t.Error("Send: expected error for malformed reply-to")
	}
}

func TestSMTPRespectsCanceledContext(t *testing.T) {
	sender := NewSMTP(Config{Host: "127.0.0.1", Port: 1, From: "no-reply@example.com"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := sender.Send(ctx, Message{To: "ada@example.com", Subject: "Hi"}); err == nil {
		t.Error("Send: expected error for canceled context")
	}
}

func TestLogSend(t *testing.T) {
	if err := NewLog("no-reply@example.com").Send(context.Background(), Message{
		To: "ada@example.com", Subject: "Hi", Body: "hello",
	}); err != nil {
		t.Fatalf("Log.Send: %v", err)
	}
}
