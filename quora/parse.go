package quora

import (
	"encoding/json"
	"regexp"
	"strings"
)

// jsonLDRE finds JSON-LD script blocks in HTML.
var jsonLDRE = regexp.MustCompile(`(?s)<script[^>]+type="application/ld\+json"[^>]*>(.*?)</script>`)

// ogRE finds Open Graph meta tags.
var ogTitleRE = regexp.MustCompile(`<meta[^>]+property="og:title"[^>]+content="([^"]*)"`)
var ogDescRE = regexp.MustCompile(`<meta[^>]+property="og:description"[^>]+content="([^"]*)"`)
var ogURLRE = regexp.MustCompile(`<meta[^>]+property="og:url"[^>]+content="([^"]*)"`)

// hrefQuestionRE finds question link paths in HTML.
var hrefQuestionRE = regexp.MustCompile(`href="(/[A-Za-z][A-Za-z0-9_-]{5,})"`)

// jsonLDQuestion is the JSON-LD schema for a Quora question.
type jsonLDQuestion struct {
	Type        string        `json:"@type"`
	Name        string        `json:"name"`
	Text        string        `json:"text"`
	AnswerCount int           `json:"answerCount"`
	UpvoteCount int           `json:"upvoteCount"`
	DateCreated string        `json:"dateCreated"`
	URL         string        `json:"url"`
	Accepted    *jsonLDAnswer `json:"acceptedAnswer"`
	Answers     []jsonLDAnswer `json:"suggestedAnswer"`
}

// jsonLDAnswer is the JSON-LD schema for a Quora answer.
type jsonLDAnswer struct {
	Type        string        `json:"@type"`
	Text        string        `json:"text"`
	UpvoteCount int           `json:"upvoteCount"`
	DateCreated string        `json:"dateCreated"`
	Author      *jsonLDAuthor `json:"author"`
}

// jsonLDAuthor is a person in JSON-LD.
type jsonLDAuthor struct {
	Type string `json:"@type"`
	Name string `json:"name"`
}

// ParseQuestion extracts a Question and its answers from HTML.
// It tries JSON-LD first, then falls back to OG tags.
func ParseQuestion(html []byte, pageURL string) (*Question, []Answer) {
	s := string(html)

	// Try JSON-LD blocks.
	for _, m := range jsonLDRE.FindAllStringSubmatch(s, -1) {
		raw := strings.TrimSpace(m[1])
		var q jsonLDQuestion
		if err := json.Unmarshal([]byte(raw), &q); err != nil {
			continue
		}
		if q.Type != "Question" && q.Type != "https://schema.org/Question" {
			continue
		}
		u := q.URL
		if u == "" {
			u = pageURL
		}
		question := &Question{
			URL:         u,
			Title:       q.Name,
			Description: q.Text,
			AnswerCount: q.AnswerCount,
			CreatedAt:   q.DateCreated,
		}

		var answers []Answer
		if q.Accepted != nil {
			a := answerFromLD(*q.Accepted, u)
			answers = append(answers, a)
		}
		for _, a := range q.Answers {
			answers = append(answers, answerFromLD(a, u))
		}
		return question, answers
	}

	// Fallback to OG tags.
	title := ogMatch(ogTitleRE, s)
	desc := ogMatch(ogDescRE, s)
	u := ogMatch(ogURLRE, s)
	if u == "" {
		u = pageURL
	}
	if title == "" && desc == "" {
		return nil, nil
	}
	return &Question{
		URL:         u,
		Title:       title,
		Description: desc,
	}, nil
}

// ParseSearch extracts SearchResult records from a Quora search results page.
// It finds question-like href paths and deduplicates them.
func ParseSearch(html []byte) []SearchResult {
	s := string(html)
	seen := map[string]bool{}
	var out []SearchResult

	for _, m := range hrefQuestionRE.FindAllStringSubmatch(s, -1) {
		path := m[1]
		// Skip Quora navigation paths.
		if isNavigationPath(path) {
			continue
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		u := "https://www." + Host + path
		out = append(out, SearchResult{
			URL:   u,
			Title: slugToTitle(strings.Trim(path, "/")),
			Type:  "question",
		})
	}
	return out
}

// ParseSpace extracts a Space record from a Quora Space page.
func ParseSpace(html []byte, pageURL string) *Space {
	s := string(html)
	name := ogMatch(ogTitleRE, s)
	desc := ogMatch(ogDescRE, s)
	u := ogMatch(ogURLRE, s)
	if u == "" {
		u = pageURL
	}
	if name == "" {
		return nil
	}
	return &Space{
		URL:         u,
		Name:        name,
		Description: desc,
	}
}

// answerFromLD converts a JSON-LD answer to an Answer record.
func answerFromLD(a jsonLDAnswer, questionURL string) Answer {
	author := ""
	if a.Author != nil {
		author = a.Author.Name
	}
	return Answer{
		QuestionURL: questionURL,
		Author:      author,
		Text:        a.Text,
		Upvotes:     a.UpvoteCount,
		CreatedAt:   a.DateCreated,
	}
}

// ogMatch extracts the content attribute from an OG meta tag match.
func ogMatch(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return htmlUnescape(m[1])
}

// htmlUnescape decodes basic HTML entities.
func htmlUnescape(s string) string {
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&#39;", "'")
	return s
}

// slugToTitle converts a URL slug to a human-readable title.
// "What-is-Go-programming-language" => "What is Go programming language"
func slugToTitle(slug string) string {
	return strings.ReplaceAll(slug, "-", " ")
}

// navigationPaths are Quora URL paths that are not question pages.
var navigationPaths = map[string]bool{
	"/login":    true,
	"/signup":   true,
	"/about":    true,
	"/careers":  true,
	"/privacy":  true,
	"/terms":    true,
	"/contact":  true,
	"/policies": true,
	"/sitemap":  true,
	"/feedback": true,
	"/help":     true,
}

// isNavigationPath reports whether path is a Quora navigation or utility path
// rather than a question page.
func isNavigationPath(path string) bool {
	if navigationPaths[path] {
		return true
	}
	// Skip paths with dots (file extensions), multiple path segments for
	// nav, and very short paths.
	clean := strings.Trim(path, "/")
	if strings.Contains(clean, ".") {
		return true
	}
	if len(clean) < 6 {
		return true
	}
	// Skip search, profile, topic, space paths.
	for _, prefix := range []string{"search", "profile", "q/", "topic/", "tag/"} {
		if strings.HasPrefix(clean, prefix) {
			return true
		}
	}
	return false
}
