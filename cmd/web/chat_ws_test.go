package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func chatWebSocketURL(srv *httptest.Server, conversationID string) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/conversations/" + conversationID + "/ws"
}

func dialChatSocket(t *testing.T, srv *httptest.Server, cookie *http.Cookie, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	header := http.Header{}
	if cookie != nil {
		header.Set("Cookie", cookie.Name+"="+cookie.Value)
	}
	if origin != "" {
		header.Set("Origin", origin)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return websocket.Dial(ctx, chatWebSocketURL(srv, "10"), &websocket.DialOptions{HTTPHeader: header})
}

func readSocketMessage(t *testing.T, conn *websocket.Conn) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read WebSocket message: %v", err)
	}
	return string(data)
}

func postFormToServer(t *testing.T, srv *httptest.Server, path string, form url.Values, cookie *http.Cookie) *http.Response {
	t.Helper()
	if form.Get(csrfFieldName) == "" {
		form.Set(csrfFieldName, testCSRFToken)
	}

	req, err := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	req.AddCookie(csrfCookie())

	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

func TestConversationSocketAuthAndOrigin(t *testing.T) {
	t.Run("anonymous redirected before upgrade", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := getWithCookie(router, "/conversations/10/ws", nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
			t.Fatalf("status = %d, Location = %q; want 303 /login", rec.Code, rec.Header().Get("Location"))
		}
	})

	t.Run("non-participant forbidden before upgrade", func(t *testing.T) {
		f := seedChat(t)
		router := testRouter(t, f.store)

		rec := getWithCookie(router, "/conversations/10/ws", f.otherCookie)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
		}
	})

	t.Run("cross-origin handshake rejected", func(t *testing.T) {
		f := seedChat(t)
		srv := httptest.NewServer(testApplication(t, f.store).routes())
		t.Cleanup(srv.Close)

		conn, resp, err := dialChatSocket(t, srv, f.ownerCookie, "http://evil.example")
		if err == nil {
			_ = conn.CloseNow()
			t.Fatal("cross-origin WebSocket handshake succeeded")
		}
		if resp == nil || resp.StatusCode != http.StatusForbidden {
			status := 0
			if resp != nil {
				status = resp.StatusCode
			}
			t.Fatalf("cross-origin status = %d, want %d", status, http.StatusForbidden)
		}
	})
}

func TestConversationSocketInitialEventAndBroadcast(t *testing.T) {
	f := seedChat(t)
	srv := httptest.NewServer(testApplication(t, f.store).routes())
	t.Cleanup(srv.Close)

	conn, _, err := dialChatSocket(t, srv, f.ownerCookie, srv.URL)
	if err != nil {
		t.Fatalf("dial WebSocket: %v", err)
	}
	defer conn.CloseNow()

	if got := readSocketMessage(t, conn); got != `{"type":"messages"}` {
		t.Fatalf("initial message = %q, want messages event", got)
	}

	resp := postFormToServer(t, srv, "/conversations/10/messages", url.Values{
		"body": {"Hello from Grace"},
	}, f.recruiterCookie)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("send status = %d, body = %q; want 303", resp.StatusCode, body)
	}

	if got := readSocketMessage(t, conn); got != `{"type":"messages"}` {
		t.Fatalf("broadcast message = %q, want messages event", got)
	}
	if len(f.store.createdMessages) != 1 || f.store.createdMessages[0].Body != "Hello from Grace" {
		t.Fatalf("created messages = %+v", f.store.createdMessages)
	}
}

func TestConversationPageLoadsChatScript(t *testing.T) {
	f := seedChat(t)
	router := testRouter(t, f.store)

	rec := getWithCookie(router, "/conversations/10", f.recruiterCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), `src="/static/js/chat.js"`) {
		t.Error("conversation page missing chat script")
	}

	rec = getWithCookie(router, "/static/js/chat.js", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("chat.js status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "new WebSocket") {
		t.Error("served chat.js missing WebSocket client")
	}
}
