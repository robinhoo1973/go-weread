package weread

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoginFlow(t *testing.T) {
	var loginBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wxticket":
			_ = json.NewEncoder(w).Encode(map[string]any{"signature": "sig", "timeStamp": 1760000000000})
		case "/connect/sdk/qrconnect":
			_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "uuid": "uuid-1"})
		case "/connect/l/qrconnect":
			_ = json.NewEncoder(w).Encode(map[string]any{"wx_errcode": 405, "wx_code": "wx-code"})
		case "/login":
			if err := json.NewDecoder(r.Body).Decode(&loginBody); err != nil {
				t.Error(err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"vid": "12345", "accessToken": "access", "refreshToken": "refresh",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "credentials.json")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	creds, err := Login(ctx, LoginOptions{
		BaseURL: srv.URL, WeChatBaseURL: srv.URL, LongBaseURL: srv.URL,
		CredentialsPath: path, DeviceID: "device-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if creds.VID != "12345" || creds.AccessToken != "access" || creds.DeviceID != "device-1" {
		t.Fatalf("creds = %#v", creds)
	}
	if loginBody["code"] != "wx-code" {
		t.Fatalf("login body = %#v", loginBody)
	}
	loaded, err := LoadCredentials(path)
	if err != nil {
		t.Fatal(err)
	}
	if *loaded != *creds {
		t.Fatalf("loaded = %#v, want %#v", loaded, creds)
	}
}

func TestMobileAddBookmarkAndReview(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("vid") != "vid-1" || r.Header.Get("accessToken") != "token-1" {
			t.Errorf("missing auth headers: %v", r.Header)
		}
		calls = append(calls, r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{"errCode": 0})
	}))
	defer srv.Close()

	client, err := NewMobileClient(Credentials{VID: "vid-1", AccessToken: "token-1", RefreshToken: "refresh", DeviceID: "device"})
	if err != nil {
		t.Fatal(err)
	}
	client.BaseURL = srv.URL
	if err := client.AddBookmark(context.Background(), "book", 7, "1-2", "text"); err != nil {
		t.Fatal(err)
	}
	if err := client.AddReview(context.Background(), "book", "note", "1-2", "text", 7, true); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0] != "/book/addBookmark" || calls[1] != "/review/add" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestMobileRefresh(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"vid": "vid-1", "accessToken": "fresh", "refreshToken": "refresh-2",
			})
		case "/book/addBookmark":
			if r.Header.Get("accessToken") != "fresh" {
				t.Errorf("accessToken = %q", r.Header.Get("accessToken"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"errCode": 0})
		}
	}))
	defer srv.Close()

	client, err := NewMobileClient(Credentials{VID: "vid-1", RefreshToken: "refresh-1", DeviceID: "device"})
	if err != nil {
		t.Fatal(err)
	}
	client.BaseURL = srv.URL
	if err := client.AddBookmark(context.Background(), "book", 1, "1-2", "text"); err != nil {
		t.Fatal(err)
	}
	if client.Credentials.AccessToken != "fresh" || client.Credentials.RefreshToken != "refresh-2" {
		t.Fatalf("credentials = %#v", client.Credentials)
	}
}

func TestQRAndCredentialsValidation(t *testing.T) {
	lines, err := QRLines("https://example.com/confirm")
	if err != nil || len(lines) == 0 || !strings.Contains(strings.Join(lines, ""), "█") {
		t.Fatalf("QR lines = %d, err=%v", len(lines), err)
	}
	if _, err := NewMobileClient(Credentials{}); err == nil {
		t.Fatal("empty credentials accepted")
	}
}

func TestLegacyEinkCredentials(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WEREAD_CONFIG_DIR", dir)
	legacy := filepath.Join(dir, "accounts", "default", "clients")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"eink":{"vid":"42","accessToken":"a","refreshToken":"r","deviceId":"d"}}`)
	if err := os.WriteFile(filepath.Join(legacy, "eink.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	creds, err := LoadCredentials("")
	if err != nil {
		t.Fatal(err)
	}
	if creds.VID != "42" || creds.RefreshToken != "r" || creds.DeviceID != "d" {
		t.Fatalf("legacy creds = %#v", creds)
	}
}
