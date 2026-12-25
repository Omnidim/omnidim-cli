package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Omnidim/omnidim-cli/internal/exit"
	"github.com/Omnidim/omnidim-cli/internal/version"
)

const (
	defaultBaseURL = "https://omnidim.io/api/v1"
	readAttempts   = 3
	longestWait    = 10 * time.Second
)

type Client struct {
	BaseURL string
	key     string
	http    *http.Client
}

type Request struct {
	Method      string
	Path        string
	Query       url.Values
	Headers     map[string]string
	Body        []byte
	ContentType string
	ReadOnly    bool
}

func BaseURL() (string, error) {
	raw := strings.TrimRight(os.Getenv("OMNIDIM_BASE_URL"), "/")
	if raw == "" {
		return defaultBaseURL, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "", exit.Input("OMNIDIM_BASE_URL is not a URL", "")
	}
	address := net.ParseIP(parsed.Hostname())
	local := parsed.Hostname() == "localhost" || (address != nil && address.IsLoopback())
	if parsed.Scheme != "https" && (parsed.Scheme != "http" || !local) {
		return "", exit.Input("OMNIDIM_BASE_URL must start with https://", "Plain http would send your API key unprotected.")
	}
	return raw, nil
}

func New(key string) (*Client, error) {
	base, err := BaseURL()
	if err != nil {
		return nil, err
	}
	return &Client{BaseURL: base, key: key, http: &http.Client{Timeout: 60 * time.Second, CheckRedirect: refuseRedirect}}, nil
}

func refuseRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (c *Client) URL(r Request) string {
	full := c.BaseURL + r.Path
	if len(r.Query) > 0 {
		full += "?" + r.Query.Encode()
	}
	return full
}

func (c *Client) Do(ctx context.Context, r Request) ([]byte, error) {
	attempts := 1
	if r.ReadOnly {
		attempts = readAttempts
	}
	var last error
	for attempt := range attempts {
		body, wait, err := c.once(ctx, r)
		if err == nil || wait < 0 {
			return body, err
		}
		last = err
		if attempt == attempts-1 {
			break
		}
		if wait == 0 {
			wait = time.Duration(attempt+1) * 500 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return nil, interrupted(ctx)
		case <-time.After(min(wait, longestWait)):
		}
	}
	return nil, last
}

const doNotRetry = time.Duration(-1)

func (c *Client) once(ctx context.Context, r Request) ([]byte, time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, r.Method, c.URL(r), bytes.NewReader(r.Body))
	if err != nil {
		return nil, doNotRetry, err
	}
	request.Header.Set("Authorization", "Bearer "+c.key)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "omnidim-cli/"+version.Version)
	request.Header.Set("X-OmniDimension-Lang", "go")
	request.Header.Set("X-OmniDimension-Runtime", "go")
	request.Header.Set("X-OmniDimension-Runtime-Version", strings.TrimPrefix(runtime.Version(), "go"))
	request.Header.Set("X-OmniDimension-OS", runtime.GOOS)
	request.Header.Set("X-OmniDimension-Arch", runtime.GOARCH)
	if r.ContentType != "" {
		request.Header.Set("Content-Type", r.ContentType)
	}
	for name, value := range r.Headers {
		request.Header.Set(name, value)
	}
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, doNotRetry, interrupted(ctx)
		}
		return nil, 0, unreachable(r, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, 0, unreachable(r, err)
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return body, doNotRetry, nil
	}
	return nil, retryWait(response), failure(r, response, body)
}

func interrupted(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &exit.Error{Code: exit.APIError, Message: "stopped waiting: the time limit passed"}
	}
	return exit.Stopped()
}

const MayHaveGoneThrough = "The request may have gone through. Check before you run it again, so it does not happen twice."

func unreachable(r Request, err error) error {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		err = wrapped.Err
	}
	hint := "Check your connection, then run it again."
	if !r.ReadOnly {
		hint = MayHaveGoneThrough
	}
	return &exit.Error{Passing: true, Unclear: !r.ReadOnly, Code: exit.APIError, Message: "no answer from the OmniDimension API: " + err.Error(), Hint: hint}
}

func retryWait(response *http.Response) time.Duration {
	switch response.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		seconds, _ := strconv.Atoi(response.Header.Get("Retry-After"))
		return time.Duration(max(seconds, 0)) * time.Second
	}
	return doNotRetry
}

func failure(r Request, response *http.Response, body []byte) error {
	message, reference := "", response.Header.Get("X-Request-Id")
	var fields map[string]any
	if json.Unmarshal(body, &fields) == nil {
		message = firstText(fields, "error_description", "error", "detail", "message")
		if reference == "" {
			reference = firstText(fields, "request_id", "ref")
		}
	}
	if message == "" {
		message = fmt.Sprintf("the API answered %s", response.Status)
	}
	found := &exit.Error{Code: exit.APIError, Message: message, RequestID: reference}
	found.Passing = response.StatusCode >= 500 || response.StatusCode == http.StatusTooManyRequests
	if response.StatusCode >= 500 && !r.ReadOnly {
		found.Unclear = true
		found.Hint = MayHaveGoneThrough
	}
	switch response.StatusCode {
	case http.StatusUnauthorized:
		found.Code = exit.NotSignedIn
		found.Hint = "Run `omnidim doctor` to see which key was used, or `omnidim login` to sign in."
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		found.Code = exit.WrongInput
	}
	return found
}

func firstText(fields map[string]any, names ...string) string {
	for _, name := range names {
		if value, ok := fields[name].(string); ok && value != "" {
			return value
		}
	}
	return ""
}
