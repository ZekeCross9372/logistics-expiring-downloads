package infrai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPresignDownloadRetriesAndBuildsRequest(t *testing.T) {
	t.Parallel()

	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s", r.Method)
		}
		wantPath := "/v1/storage/object/presign/" + "private-logistics/routes/2026%20west.pdf"
		if r.URL.EscapedPath() != wantPath {
			t.Fatalf("path = %s", r.URL.EscapedPath())
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("authorization header missing")
		}
		if attempts == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"ok":false,"error":"rate limited"}`))
			return
		}

		var request PresignRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Op != "get" || request.ExpiresSeconds != 300 || request.IdempotencyKey != "req-123" {
			t.Fatalf("request = %#v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"data":{"url":"https://download.example/signed"},"metadata":{}}`))
	}))
	defer server.Close()

	client, err := New("test-key", WithBaseURL(server.URL), WithMaxRetries(1))
	if err != nil {
		t.Fatal(err)
	}
	var delays []time.Duration
	client.sleep = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}

	download, err := client.PresignDownload(context.Background(), "private-logistics", "routes/2026 west.pdf", 300, `attachment; filename="route.pdf"`, "req-123")
	if err != nil {
		t.Fatal(err)
	}
	if download.URL != "https://download.example/signed" {
		t.Fatalf("url = %s", download.URL)
	}
	if len(delays) != 1 || delays[0] != 2*time.Second {
		t.Fatalf("delays = %v", delays)
	}
}

func TestCreateBucketUsesBucketField(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/storage/bucket/create" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body) != 1 || body["bucket"] != "private-logistics" {
			t.Fatalf("body = %#v", body)
		}
		_, _ = w.Write([]byte(`{"ok":true,"data":{},"metadata":{}}`))
	}))
	defer server.Close()

	client, err := New("test-key", WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	if err := client.CreateBucket(context.Background(), "private-logistics"); err != nil {
		t.Fatal(err)
	}
}
