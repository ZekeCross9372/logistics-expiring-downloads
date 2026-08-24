package infrai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.infrai.cc"

type Client struct {
	baseURL    string
	apiKey     string
	http       *http.Client
	maxRetries int
	sleep      func(context.Context, time.Duration) error
}

type Option func(*Client)

func WithBaseURL(baseURL string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(baseURL, "/") }
}

func WithHTTPClient(httpClient *http.Client) Option {
	return func(c *Client) { c.http = httpClient }
}

func WithMaxRetries(maxRetries int) Option {
	return func(c *Client) { c.maxRetries = maxRetries }
}

func New(apiKey string, options ...Option) (*Client, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("INFRAI_API_KEY is required")
	}
	c := &Client{
		baseURL:    defaultBaseURL,
		apiKey:     apiKey,
		http:       &http.Client{Timeout: 15 * time.Second},
		maxRetries: 4,
		sleep: func(ctx context.Context, delay time.Duration) error {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		},
	}
	for _, option := range options {
		option(c)
	}
	return c, nil
}

type envelope[T any] struct {
	OK       bool            `json:"ok"`
	Data     T               `json:"data"`
	Error    json.RawMessage `json:"error"`
	Metadata json.RawMessage `json:"metadata"`
}

type bucketCreateRequest struct {
	Bucket string `json:"bucket"`
}

type PresignRequest struct {
	Op                  string `json:"op"`
	ExpiresSeconds      int    `json:"expires_seconds,omitempty"`
	ResponseDisposition string `json:"response_disposition,omitempty"`
	IdempotencyKey      string `json:"idempotency_key,omitempty"`
}

type PresignedDownload struct {
	URL       string `json:"url"`
	Method    string `json:"method,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

func (c *Client) CreateBucket(ctx context.Context, bucket string) error {
	if bucket == "" {
		return errors.New("bucket is required")
	}
	_, err := call[json.RawMessage](ctx, c, http.MethodPost, "/v1/storage/bucket/create", bucketCreateRequest{Bucket: bucket})
	return err
}

// PresignDownload implements the infrai.storage.object.presign call pattern.
func (c *Client) PresignDownload(ctx context.Context, bucket, key string, expiresSeconds int, disposition, idempotencyKey string) (PresignedDownload, error) {
	if bucket == "" || key == "" {
		return PresignedDownload{}, errors.New("bucket and key are required")
	}
	if expiresSeconds <= 0 {
		return PresignedDownload{}, errors.New("expires_seconds must be positive")
	}
	path := "/v1/storage/object/presign/" + url.PathEscape(bucket) + "/" + escapeObjectKey(key)
	request := PresignRequest{
		Op:                  "get",
		ExpiresSeconds:      expiresSeconds,
		ResponseDisposition: disposition,
		IdempotencyKey:      idempotencyKey,
	}
	return call[PresignedDownload](ctx, c, http.MethodPost, path, request)
}

func escapeObjectKey(key string) string {
	parts := strings.Split(key, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func call[T any](ctx context.Context, c *Client, method, path string, body any) (T, error) {
	var zero T
	payload, err := json.Marshal(body)
	if err != nil {
		return zero, fmt.Errorf("encode request: %w", err)
	}

	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(payload))
		if err != nil {
			return zero, fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
		req.Header.Set("Content-Type", "application/json")

		response, err := c.http.Do(req)
		if err != nil {
			return zero, fmt.Errorf("send request: %w", err)
		}
		responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		response.Body.Close()
		if readErr != nil {
			return zero, fmt.Errorf("read response: %w", readErr)
		}

		if response.StatusCode == http.StatusTooManyRequests && attempt < c.maxRetries {
			delay := retryDelay(response.Header.Get("Retry-After"), attempt, time.Now())
			if err := c.sleep(ctx, delay); err != nil {
				return zero, err
			}
			continue
		}

		var env envelope[T]
		if err := json.Unmarshal(responseBody, &env); err != nil {
			return zero, fmt.Errorf("decode response (HTTP %d): %w", response.StatusCode, err)
		}
		if !env.OK {
			return zero, fmt.Errorf("infrai request failed (HTTP %d): %s", response.StatusCode, describeError(env.Error))
		}
		return env.Data, nil
	}
}

func retryDelay(retryAfter string, attempt int, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(retryAfter); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return time.Second << attempt
}

func describeError(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "request rejected"
	}
	var message string
	if json.Unmarshal(raw, &message) == nil {
		return message
	}
	var detail struct {
		Message string `json:"message"`
		Hint    string `json:"hint"`
	}
	if json.Unmarshal(raw, &detail) == nil {
		if detail.Hint != "" {
			return detail.Hint
		}
		if detail.Message != "" {
			return detail.Message
		}
	}
	return string(raw)
}
