package server

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/ygelfand/posterlink/internal/pool"
)

// syncBuffer collects log output; the fetch path can log from more than one
// goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newLoggingServer(t *testing.T, level slog.Level, sources []pool.Source) (*Server, *syncBuffer) {
	t.Helper()
	out := &syncBuffer{}
	s := New(nil, 0, slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: level})))
	s.pool.Set(sources)
	return s, out
}

func TestThrottleWarningCarriesReason(t *testing.T) {
	origin := newOrigin(t, nil)
	s, logs := newLoggingServer(t, slog.LevelInfo, []pool.Source{
		src("wikidata", origin.URL+"/throttled-a.jpg"),
	})

	resp := get(t, s, "/poster.jpg")
	resp.Body.Close()

	got := logs.String()
	for _, want := range []string{"429", "retry-after 7", "Wikimedia Error"} {
		if !strings.Contains(got, want) {
			t.Errorf("warning is missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "image request") {
		t.Error("per-request detail logged without -v")
	}
}

func TestVerboseLogsEveryImageRequest(t *testing.T) {
	origin := newOrigin(t, map[string][]byte{"/good.jpg": jpegBytes(t)})
	s, logs := newLoggingServer(t, slog.LevelDebug, []pool.Source{
		src("tmdb", origin.URL+"/good.jpg"),
	})

	resp := get(t, s, "/poster.jpg")
	resp.Body.Close()

	got := logs.String()
	for _, want := range []string{"image request", "status=200", "user_agent=posterlink", "took="} {
		if !strings.Contains(got, want) {
			t.Errorf("debug log is missing %q:\n%s", want, got)
		}
	}
}

func TestVerboseLogsThrottleHeaders(t *testing.T) {
	origin := newOrigin(t, nil)
	s, logs := newLoggingServer(t, slog.LevelDebug, []pool.Source{
		src("wikidata", origin.URL+"/throttled-a.jpg"),
	})

	resp := get(t, s, "/poster.jpg")
	resp.Body.Close()

	got := logs.String()
	for _, want := range []string{"status=429", "retry_after=7"} {
		if !strings.Contains(got, want) {
			t.Errorf("debug log is missing %q:\n%s", want, got)
		}
	}
}

func TestBodySnippet(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"title wins", "<html><head><title>Wikimedia Error</title></head><body>x</body></html>", "Wikimedia Error"},
		{"tags stripped", "<p>too  many\nrequests</p>", "too many requests"},
		{"plain text", "slow down", "slow down"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := bodySnippet(strings.NewReader(tc.body)); got != tc.want {
				t.Errorf("bodySnippet(%q) = %q, want %q", tc.body, got, tc.want)
			}
		})
	}

	t.Run("bounded", func(t *testing.T) {
		got := bodySnippet(strings.NewReader(strings.Repeat("a", 4096)))
		if len(got) > 160 {
			t.Errorf("snippet is %d bytes, want <= 160", len(got))
		}
	})
}

func TestResponseDetailEmptyWhenNothingToSay(t *testing.T) {
	resp := &http.Response{Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}
	if got := responseDetail(resp); got != "" {
		t.Errorf("responseDetail = %q, want empty", got)
	}
}
