package quora

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes quora as a kit Domain. A multi-domain host enables it
// with a single blank import:
//
//	import _ "github.com/tamnd/quora-cli/quora"
//
// The same Domain builds the standalone quora binary via cli.NewApp.
func init() { kit.Register(Domain{}) }

// Domain is the Quora driver. It carries no state; the per-run client is
// built by the factory Register hands to kit.
type Domain struct{}

// Info describes the scheme and identity that the binary inherits.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "quora",
		Hosts:  []string{Host, "www." + Host},
		Identity: kit.Identity{
			Binary: "quora",
			Short:  "Read public Quora Q&A data",
			Long: `quora turns www.quora.com into a fast, scriptable command line.

Fetch search results, question pages with answers, and Space overviews.
The client uses the Googlebot user-agent; from datacenter IPs Cloudflare
typically blocks the request (exit code 5). Run from a residential IP or
a proxy if you hit that.

Quick start:
  quora search "golang concurrency"          search questions
  quora question What-is-Go-programming      fetch a question and its answers
  quora space golang                         fetch a Space overview`,
			Site: Host,
			Repo: "https://github.com/tamnd/quora-cli",
		},
	}
}

// Register installs the client factory and all operations onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{
		Name:    "search",
		Group:   "read",
		Summary: "Search Quora questions",
		Args:    []kit.Arg{{Name: "query", Help: "search query"}},
	}, searchQuestions)

	kit.Handle(app, kit.OpMeta{
		Name:     "question",
		Group:    "read",
		Single:   true,
		Resolver: true,
		URIType:  "question",
		Summary:  "Fetch a question and its top answers",
		Args:     []kit.Arg{{Name: "ref", Help: "question slug or URL"}},
	}, getQuestion)

	kit.Handle(app, kit.OpMeta{
		Name:    "space",
		Group:   "read",
		Single:  true,
		URIType: "space",
		Summary: "Fetch a Quora Space overview",
		Args:    []kit.Arg{{Name: "ref", Help: "space name or URL"}},
	}, getSpace)
}

// newClient builds a Client from the kit Config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := DefaultConfig()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.Timeout = cfg.Timeout
	}
	return NewClient(c), nil
}

// --- input structs ---

type searchInput struct {
	Query   string  `kit:"arg" help:"search query"`
	Limit   int     `kit:"flag,inherit" help:"max results" default:"10"`
	Client  *Client `kit:"inject"`
}

type questionInput struct {
	Ref     string  `kit:"arg" help:"question slug or URL"`
	Answers int     `kit:"flag" help:"max answers to include" default:"5"`
	Client  *Client `kit:"inject"`
}

type spaceInput struct {
	Ref    string  `kit:"arg" help:"space name or URL"`
	Client *Client `kit:"inject"`
}

// --- handlers ---

func searchQuestions(ctx context.Context, in searchInput, emit func(SearchResult) error) error {
	results, err := in.Client.SearchQuestions(ctx, in.Query, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, r := range results {
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func getQuestion(ctx context.Context, in questionInput, emit func(any) error) error {
	slug := questionSlug(in.Ref)
	maxAnswers := in.Answers
	if maxAnswers <= 0 {
		maxAnswers = 5
	}
	q, answers, err := in.Client.GetQuestion(ctx, slug, maxAnswers)
	if err != nil {
		return mapErr(err)
	}
	if err := emit(q); err != nil {
		return err
	}
	for _, a := range answers {
		if err := emit(a); err != nil {
			return err
		}
	}
	return nil
}

func getSpace(ctx context.Context, in spaceInput, emit func(*Space) error) error {
	sp, err := in.Client.GetSpace(ctx, in.Ref)
	if err != nil {
		return mapErr(err)
	}
	return emit(sp)
}

// --- Resolver ---

// Classify turns a slug or URL into (uriType, id).
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("quora: empty input")
	}
	if u, err2 := url.Parse(input); err2 == nil && (u.Scheme == "http" || u.Scheme == "https") {
		path := strings.Trim(u.Path, "/")
		if strings.HasPrefix(path, "q/") {
			return "space", strings.TrimPrefix(path, "q/"), nil
		}
		return "question", path, nil
	}
	return "question", strings.Trim(input, "/"), nil
}

// Locate returns the canonical URL for a (uriType, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "question":
		return BaseURL + "/" + strings.Trim(id, "/"), nil
	case "space":
		return BaseURL + "/q/" + strings.Trim(id, "/"), nil
	default:
		return "", errs.Usage("quora has no resource type %q", uriType)
	}
}

// --- helpers ---

// questionSlug extracts the slug from a full URL or returns the input as-is.
func questionSlug(input string) string {
	input = strings.TrimSpace(input)
	if u, err := url.Parse(input); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		return strings.Trim(u.Path, "/")
	}
	return strings.Trim(input, "/")
}

// mapErr maps library sentinel errors to kit error kinds with exit codes.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrBlocked) {
		// KindRateLimited maps to exit 5; we reuse it for IP blocks.
		return errs.RateLimited("%s", err.Error())
	}
	if errors.Is(err, ErrNotFound) {
		return errs.NotFound("%s", err.Error())
	}
	return err
}

