// Package quora is the library behind the quora command: the HTTP client,
// pacing, retries, and typed data models for Quora.
//
// Quora protects its content with Cloudflare bot protection. From datacenter
// IPs, requests are challenged or blocked. The client detects Cloudflare
// responses and returns ErrBlocked so the caller can surface exit code 5.
//
// The client uses a Googlebot User-Agent since Quora explicitly allows
// Googlebot in its robots.txt. This works from residential IPs; datacenter
// IPs still get challenged by Cloudflare.
package quora

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Host is the main Quora hostname.
const Host = "quora.com"

// BaseURL is the root every request builds from.
const BaseURL = "https://www." + Host

// DefaultUserAgent is the Googlebot UA. Quora allows Googlebot in robots.txt.
const DefaultUserAgent = "Googlebot/2.1 (+http://www.google.com/bot.html)"

// ErrBlocked is returned when Quora (or Cloudflare in front of it) blocks
// the request. The caller should map this to exit code 5.
var ErrBlocked = errors.New("quora: blocked by Cloudflare; run from a residential IP")

// ErrNotFound is returned when a question or space does not exist (HTTP 404).
var ErrNotFound = errors.New("not found")

// Config holds constructor parameters for Client.
type Config struct {
	UserAgent string
	Rate      time.Duration
	Retries   int
	Timeout   time.Duration
}

// DefaultConfig returns sensible defaults for the Quora client.
func DefaultConfig() Config {
	return Config{
		UserAgent: DefaultUserAgent,
		Rate:      500 * time.Millisecond,
		Retries:   3,
		Timeout:   20 * time.Second,
	}
}

// Client is a rate-limited HTTP client for Quora pages.
type Client struct {
	cfg  Config
	http *http.Client
	last time.Time
}

// NewClient returns a Client configured with cfg.
func NewClient(cfg Config) *Client {
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// get fetches a URL with pacing and retries.
func (c *Client) get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.cfg.Retries; attempt++ {
		if attempt > 0 {
			wait := time.Duration(attempt) * 500 * time.Millisecond
			if wait > 5*time.Second {
				wait = 5 * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) ([]byte, bool, error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.5")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, true, err
	}

	// Detect Cloudflare challenge or block.
	if isCloudflareBlock(resp.StatusCode, b) {
		return nil, false, ErrBlocked
	}

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, false, ErrNotFound
	}
	if resp.StatusCode == http.StatusForbidden {
		return nil, false, ErrBlocked
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}
	return b, false, nil
}

// isCloudflareBlock reports whether the response looks like a Cloudflare
// bot challenge or block page.
func isCloudflareBlock(status int, body []byte) bool {
	s := string(body)
	hasChallenge := strings.Contains(s, "_cf_chl_opt") ||
		strings.Contains(s, "challenge-platform") ||
		strings.Contains(s, "cf-chl") ||
		(strings.Contains(s, "Just a moment") && strings.Contains(s, "challenges.cloudflare.com"))

	if hasChallenge {
		return true
	}
	if status == http.StatusForbidden && strings.Contains(s, "cloudflare") {
		return true
	}
	return false
}

// pace sleeps until at least Rate has elapsed since the last request.
func (c *Client) pace() {
	if c.cfg.Rate <= 0 {
		return
	}
	if wait := c.cfg.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

// SearchQuestions fetches Quora search results for the query string.
func (c *Client) SearchQuestions(ctx context.Context, query string, limit int) ([]SearchResult, error) {
	u := fmt.Sprintf("%s/search?q=%s&type=question", BaseURL, encodeQuery(query))
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	results := ParseSearch(body)
	if limit > 0 && limit < len(results) {
		results = results[:limit]
	}
	return results, nil
}

// GetQuestion fetches a question page by its URL slug and returns the question
// plus up to maxAnswers answers.
func (c *Client) GetQuestion(ctx context.Context, slug string, maxAnswers int) (*Question, []Answer, error) {
	rawURL := BaseURL + "/" + strings.Trim(slug, "/")
	body, err := c.get(ctx, rawURL)
	if err != nil {
		return nil, nil, err
	}
	q, answers := ParseQuestion(body, rawURL)
	if q == nil {
		q = &Question{URL: rawURL, Title: slug}
	}
	if maxAnswers > 0 && maxAnswers < len(answers) {
		answers = answers[:maxAnswers]
	}
	return q, answers, nil
}

// GetSpace fetches a Quora Space overview page.
func (c *Client) GetSpace(ctx context.Context, nameOrURL string) (*Space, error) {
	var rawURL string
	if strings.HasPrefix(nameOrURL, "https://") || strings.HasPrefix(nameOrURL, "http://") {
		rawURL = nameOrURL
	} else {
		rawURL = BaseURL + "/q/" + strings.Trim(nameOrURL, "/")
	}
	body, err := c.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	sp := ParseSpace(body, rawURL)
	if sp == nil {
		sp = &Space{URL: rawURL, Name: nameOrURL}
	}
	return sp, nil
}

// encodeQuery percent-encodes spaces in a query string for a URL parameter.
func encodeQuery(q string) string {
	return strings.ReplaceAll(q, " ", "+")
}
