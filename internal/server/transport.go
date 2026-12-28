package server

import (
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const snippetBytes = 512

type loggingTransport struct {
	base http.RoundTripper
	log  *slog.Logger
}

func (t loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := t.base.RoundTrip(req)
	took := time.Since(start).Round(time.Millisecond)

	if err != nil {
		t.log.Debug("image request failed",
			"method", req.Method,
			"url", req.URL.String(),
			"user_agent", req.Header.Get("User-Agent"),
			"took", took,
			"error", err)
		return resp, err
	}

	t.log.Debug("image request",
		"method", req.Method,
		"url", req.URL.String(),
		"user_agent", req.Header.Get("User-Agent"),
		"status", resp.StatusCode,
		"took", took,
		"length", resp.Header.Get("Content-Length"),
		"type", resp.Header.Get("Content-Type"),
		"retry_after", resp.Header.Get("Retry-After"),
		"age", resp.Header.Get("Age"),
		"cache", resp.Header.Get("X-Cache"),
		"server", resp.Header.Get("Server"))
	return resp, nil
}

var (
	titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	tagRe   = regexp.MustCompile(`<[^>]*>`)
)

// responseDetail summarizes an error response for the log: its Retry-After and
// whatever the body says, which is where Wikimedia explains a 429.
func responseDetail(resp *http.Response) string {
	var parts []string
	if v := resp.Header.Get("Retry-After"); v != "" {
		parts = append(parts, "retry-after "+v)
	}
	if s := bodySnippet(resp.Body); s != "" {
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, "; ") + ")"
}

func bodySnippet(r io.Reader) string {
	raw, err := io.ReadAll(io.LimitReader(r, snippetBytes))
	if err != nil || len(raw) == 0 {
		return ""
	}
	body := string(raw)
	if m := titleRe.FindStringSubmatch(body); m != nil {
		body = m[1]
	} else {
		body = tagRe.ReplaceAllString(body, " ")
	}
	body = strings.Join(strings.Fields(body), " ")
	if len(body) > 160 {
		body = body[:160]
	}
	return body
}
