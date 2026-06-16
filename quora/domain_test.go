package quora

import (
	"testing"
)

// These tests exercise the Domain's pure string functions: Classify and Locate.
// No network calls are made.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "quora" {
		t.Errorf("Scheme = %q, want quora", info.Scheme)
	}
	if len(info.Hosts) == 0 {
		t.Error("Hosts is empty")
	}
	if info.Identity.Binary != "quora" {
		t.Errorf("Identity.Binary = %q, want quora", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in  string
		typ string
		id  string
	}{
		{"What-is-Go-programming-language", "question", "What-is-Go-programming-language"},
		{"/What-is-Python/", "question", "What-is-Python"},
		{"https://www." + Host + "/What-is-Go", "question", "What-is-Go"},
		{"https://www." + Host + "/q/golang", "space", "golang"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestClassifyEmpty(t *testing.T) {
	_, _, err := Domain{}.Classify("")
	if err == nil {
		t.Error("Classify empty string should return error")
	}
}

func TestLocateQuestion(t *testing.T) {
	got, err := Domain{}.Locate("question", "What-is-Go")
	want := BaseURL + "/What-is-Go"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestLocateSpace(t *testing.T) {
	got, err := Domain{}.Locate("space", "golang")
	want := BaseURL + "/q/golang"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("unknown", "foo")
	if err == nil {
		t.Error("Locate with unknown type should return error")
	}
}
