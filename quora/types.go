package quora

// Question is the data model for a Quora question page.
type Question struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	AnswerCount int    `json:"answer_count"`
	Topic       string `json:"topic,omitempty"`
	CreatedAt   string `json:"created_at,omitempty"`
}

// Answer is one answer on a Quora question page.
type Answer struct {
	QuestionURL string `json:"question_url"`
	Author      string `json:"author"`
	Text        string `json:"text"`
	Upvotes     int    `json:"upvotes"`
	CreatedAt   string `json:"created_at,omitempty"`
}

// SearchResult is one item from a Quora search results page.
type SearchResult struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Snippet string `json:"snippet,omitempty"`
	Type    string `json:"type"`
}

// Space is a Quora Space (topic community) overview.
type Space struct {
	URL         string `json:"url"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}
