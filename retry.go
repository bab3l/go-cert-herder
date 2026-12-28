package certherder

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"
)

const (
	firstBackoff  = 200 * time.Millisecond
	maxBackoff    = 5 * time.Second
	maxRetryAfter = 30 * time.Second
)

// NewIdempotencyKey returns a value for the Idempotency-Key of one creation.
// With it the client may send the request again, and the server answers as the
// first time. Servers before 0.3.0 ignore the header: a repeated request can
// then create a second object, so use it only if [Client.CheckServer] succeeds.
func NewIdempotencyKey() string {
	return rand.Text()
}

// retryTransport repeats requests that are safe to repeat.
type retryTransport struct {
	base    http.RoundTripper
	retries int
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	keyed := req.Header.Get("Idempotency-Key") != ""
	repeatable := keyed
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodDelete:
		repeatable = true
	}
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		repeatable = false
	}

	backoff := firstBackoff
	for attempt := 0; ; attempt++ {
		send := req
		if attempt > 0 && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			send = req.Clone(req.Context())
			send.Body = body
		}
		resp, err := t.base.RoundTrip(send)
		if !repeatable || attempt >= t.retries || req.Context().Err() != nil {
			return resp, err
		}

		wait := backoff
		if err == nil {
			if !temporary(resp, keyed) {
				return resp, nil
			}
			if after, ok := retryAfter(resp); ok {
				if after > maxRetryAfter {
					return resp, nil
				}
				wait = after
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			_ = resp.Body.Close()
		}

		timer := time.NewTimer(wait)
		select {
		case <-req.Context().Done():
			timer.Stop()
			return nil, req.Context().Err()
		case <-timer.C:
		}
		backoff = min(2*backoff, maxBackoff)
	}
}

func temporary(resp *http.Response, keyed bool) bool {
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	case http.StatusConflict:
		// The first request with this key is still running. Other conflicts
		// stay, so the body is put back.
		if !keyed {
			return false
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(body))
		var e ErrorResponse
		return err == nil && json.Unmarshal(body, &e) == nil && e.Error.Code == APIERRORCODE_IN_PROGRESS
	}
	return false
}

func retryAfter(resp *http.Response) (time.Duration, bool) {
	seconds, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || seconds < 0 {
		return 0, false
	}
	return time.Duration(min(seconds, 3600)) * time.Second, true
}
