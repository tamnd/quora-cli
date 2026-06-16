package quora

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.UserAgent == "" {
		t.Error("UserAgent is empty")
	}
	if cfg.Rate <= 0 {
		t.Errorf("Rate = %v, want > 0", cfg.Rate)
	}
	if cfg.Retries <= 0 {
		t.Errorf("Retries = %d, want > 0", cfg.Retries)
	}
	if cfg.Timeout <= 0 {
		t.Errorf("Timeout = %v, want > 0", cfg.Timeout)
	}
}

func TestNewClientNotNil(t *testing.T) {
	c := NewClient(DefaultConfig())
	if c == nil {
		t.Fatal("NewClient returned nil")
	}
}

func TestErrBlocked(t *testing.T) {
	if ErrBlocked == nil {
		t.Error("ErrBlocked is nil")
	}
	if ErrBlocked.Error() == "" {
		t.Error("ErrBlocked has empty message")
	}
}

func TestErrNotFound(t *testing.T) {
	if ErrNotFound == nil {
		t.Error("ErrNotFound is nil")
	}
}

func TestGetFromTestServer(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Header.Get("User-Agent") == "" {
			t.Error("request has no User-Agent")
		}
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.Rate = 0
	cfg.Retries = 0
	c := NewClient(cfg)

	body, err := c.get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "hello" {
		t.Errorf("body = %q, want hello", body)
	}
	if !called {
		t.Error("server was not called")
	}
}

func TestGetDetectsCloudflare(t *testing.T) {
	cfHTML := `<!DOCTYPE html><html><head><title>Just a moment...</title></head><body>
<script>window._cf_chl_opt={cFPWv:'g'};</script>
<script src="https://challenges.cloudflare.com/turnstile/v0/api.js"></script>
</body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(cfHTML))
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.Rate = 0
	cfg.Retries = 0
	c := NewClient(cfg)

	_, err := c.get(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected error for Cloudflare block, got nil")
	}
	if err != ErrBlocked {
		t.Errorf("err = %v, want ErrBlocked", err)
	}
}

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("recovered"))
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.Rate = 0
	cfg.Retries = 5
	c := NewClient(cfg)

	body, err := c.get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "recovered" {
		t.Errorf("body = %q, want recovered", body)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
}

func TestContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cfg := DefaultConfig()
	cfg.Rate = 0
	cfg.Retries = 0
	c := NewClient(cfg)

	_, err := c.get(ctx, "http://127.0.0.1:1")
	if err == nil {
		t.Error("expected error with cancelled context, got nil")
	}
}

func TestParseQuestionFromHTML(t *testing.T) {
	html := []byte(`<!DOCTYPE html>
<html>
<head>
<meta property="og:title" content="What is Go programming language?" />
<meta property="og:description" content="Go is an open source language." />
<meta property="og:url" content="https://www.quora.com/What-is-Go-programming-language" />
<script type="application/ld+json">
{
  "@context": "https://schema.org",
  "@type": "Question",
  "name": "What is Go programming language?",
  "text": "I want to understand Go better.",
  "answerCount": 12,
  "dateCreated": "2018-01-15",
  "url": "https://www.quora.com/What-is-Go-programming-language",
  "acceptedAnswer": {
    "@type": "Answer",
    "text": "Go is a statically typed compiled language.",
    "upvoteCount": 450,
    "dateCreated": "2018-01-16",
    "author": {
      "@type": "Person",
      "name": "Jane Smith"
    }
  }
}
</script>
</head>
<body></body>
</html>`)

	q, answers := ParseQuestion(html, "https://www.quora.com/What-is-Go-programming-language")
	if q == nil {
		t.Fatal("ParseQuestion returned nil question")
	}
	if q.Title != "What is Go programming language?" {
		t.Errorf("Title = %q, want 'What is Go programming language?'", q.Title)
	}
	if q.AnswerCount != 12 {
		t.Errorf("AnswerCount = %d, want 12", q.AnswerCount)
	}
	if len(answers) == 0 {
		t.Error("expected at least one answer")
	} else {
		if answers[0].Author != "Jane Smith" {
			t.Errorf("Answer author = %q, want Jane Smith", answers[0].Author)
		}
		if answers[0].Upvotes != 450 {
			t.Errorf("Answer upvotes = %d, want 450", answers[0].Upvotes)
		}
	}
}

func TestParseSearchFromHTML(t *testing.T) {
	html := []byte(`<!DOCTYPE html>
<html>
<head><title>golang - Quora</title></head>
<body>
<div class="q-box">
  <a href="/How-do-you-learn-Go">How do you learn Go?</a>
  <a href="/What-is-Golang-used-for">What is Golang used for?</a>
  <a href="/login">Login</a>
</div>
</body>
</html>`)

	results := ParseSearch(html)
	if len(results) == 0 {
		t.Error("ParseSearch returned no results")
	}
	for _, r := range results {
		if r.URL == "" {
			t.Error("result has empty URL")
		}
		if r.Type != "question" {
			t.Errorf("result type = %q, want question", r.Type)
		}
	}
}

func TestParseSpaceFromHTML(t *testing.T) {
	html := []byte(`<!DOCTYPE html>
<html>
<head>
<meta property="og:title" content="Golang Space" />
<meta property="og:description" content="A space about Go programming." />
<meta property="og:url" content="https://www.quora.com/q/golang" />
</head>
<body></body>
</html>`)

	sp := ParseSpace(html, "https://www.quora.com/q/golang")
	if sp == nil {
		t.Fatal("ParseSpace returned nil")
	}
	if sp.Name != "Golang Space" {
		t.Errorf("Name = %q, want Golang Space", sp.Name)
	}
}

func TestGetQuestionFromTestServer(t *testing.T) {
	html := `<!DOCTYPE html><html><head>
<meta property="og:title" content="What is Go?" />
<meta property="og:description" content="Go is a language." />
<meta property="og:url" content="https://www.quora.com/What-is-Go" />
</head><body></body></html>`

	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte(html))
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.Rate = 0
	cfg.Retries = 0
	c := NewClient(cfg)
	// Use the test server URL directly via get.
	body, err := c.get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Error("server was not called")
	}
	q, _ := ParseQuestion(body, srv.URL)
	if q == nil {
		t.Fatal("ParseQuestion returned nil")
	}
	if q.Title != "What is Go?" {
		t.Errorf("Title = %q, want 'What is Go?'", q.Title)
	}
}

func TestIsCloudflareBlock(t *testing.T) {
	cfBody := []byte(`<html><head><title>Just a moment...</title></head>
<body><script>window._cf_chl_opt={}</script>
<script src="https://challenges.cloudflare.com/"></script>
</body></html>`)
	if !isCloudflareBlock(403, cfBody) {
		t.Error("expected isCloudflareBlock to return true for CF challenge page")
	}

	normalBody := []byte(`<html><body>Hello</body></html>`)
	if isCloudflareBlock(200, normalBody) {
		t.Error("expected isCloudflareBlock to return false for normal page")
	}
}

func TestHostConstant(t *testing.T) {
	if Host == "" {
		t.Error("Host is empty")
	}
	if BaseURL == "" {
		t.Error("BaseURL is empty")
	}
}

