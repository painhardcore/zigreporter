package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	gofeed "github.com/mmcdole/gofeed"
	"github.com/painhardcore/zigreporter/ziglang"
)

func TestEscapeMarkdown(t *testing.T) {
	// Test case 1: No special characters
	input := "Hello, world!"
	expected := "Hello, world!"
	output := escapeMarkdown(input)
	if output != expected {
		t.Errorf("Expected %q, but got %q", expected, output)
	}

	// Test case 2: One special character
	input = "Hello, _world_!"
	expected = "Hello, \\_world\\_!"
	output = escapeMarkdown(input)
	if output != expected {
		t.Errorf("Expected %q, but got %q", expected, output)
	}

	// Test case 3: Multiple special characters
	input = "Hello, *world*! [Link](https://example.com)"
	expected = "Hello, \\*world\\*! \\[Link\\]\\(https://example.com\\)"
	output = escapeMarkdown(input)
	if output != expected {
		t.Errorf("Expected %q, but got %q", expected, output)
	}

	// Test case 4: Empty string
	input = ""
	expected = ""
	output = escapeMarkdown(input)
	if output != expected {
		t.Errorf("Expected %q, but got %q", expected, output)
	}
}
func TestGetFieldValues(t *testing.T) {
	// Test case 1: Single field
	item := &gofeed.Item{Title: "Test post"}
	fields := []string{"Title"}
	expected := []interface{}{"Test post"}
	output := getFieldValues(item, fields)
	if !reflect.DeepEqual(output, expected) {
		t.Errorf("Expected %v, but got %v", expected, output)
	}

	// Test case 2: Multiple fields
	item = &gofeed.Item{Title: "Test post", Link: "https://example.com/post"}
	fields = []string{"Title", "Link"}
	expected = []interface{}{"Test post", "https://example.com/post"}
	output = getFieldValues(item, fields)
	if !reflect.DeepEqual(output, expected) {
		t.Errorf("Expected %v, but got %v", expected, output)
	}

	// Test case 3: Empty fields
	item = &gofeed.Item{Title: "Test post", Link: "https://example.com/post"}
	fields = []string{}
	expected = []interface{}{}
	output = getFieldValues(item, fields)
	if !reflect.DeepEqual(output, expected) {
		t.Errorf("Expected %v, but got %v", expected, output)
	}
}

// fakeChat records sent messages and fails once failAfter messages were accepted.
type fakeChat struct {
	sent      []string
	failAfter int
}

func (c *fakeChat) send(text string, _ bool) error {
	if len(c.sent) == c.failAfter {
		return errors.New("telegram is down")
	}
	c.sent = append(c.sent, text)
	return nil
}

func useTempState(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.Mkdir("last", 0o755); err != nil {
		t.Fatal(err)
	}
}

// serveFeed serves an RSS feed with the given GUIDs, newest first.
func serveFeed(t *testing.T, guids ...string) string {
	t.Helper()
	var items strings.Builder
	for _, g := range guids {
		fmt.Fprintf(&items, "<item><title>%s</title><guid>%s</guid></item>", g, g)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<rss version="2.0"><channel><title>t</title>%s</channel></rss>`, items.String())
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestProcessFeed(t *testing.T) {
	cfg := FeedConfig{Template: "%s", Fields: []string{"Title"}}
	tests := []struct {
		name      string
		last      string
		failAfter int
		wantSent  []string
		wantLast  string
		wantErr   bool
	}{
		{name: "sends new items oldest first", last: "a", failAfter: 9, wantSent: []string{"b", "c"}, wantLast: "c"},
		{name: "nothing new", last: "c", failAfter: 9, wantLast: "c"},
		{name: "keeps progress when sending fails", last: "a", failAfter: 1, wantSent: []string{"b"}, wantLast: "b", wantErr: true},
		{name: "last item gone from feed sends the newest", last: "gone", failAfter: 9, wantSent: []string{"c"}, wantLast: "c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useTempState(t)
			url := serveFeed(t, "c", "b", "a")
			if err := setLastItem(url, tt.last); err != nil {
				t.Fatal(err)
			}
			chat := &fakeChat{failAfter: tt.failAfter}

			err := processFeed(gofeed.NewParser(), url, cfg, chat.send)

			if (err != nil) != tt.wantErr {
				t.Errorf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !slices.Equal(chat.sent, tt.wantSent) {
				t.Errorf("sent %q, want %q", chat.sent, tt.wantSent)
			}
			if got, err := getLastItem(url); err != nil || got != tt.wantLast {
				t.Errorf("last = %q, %v; want %q", got, err, tt.wantLast)
			}
		})
	}
}

func TestProcessFeedReturnsHTTPError(t *testing.T) {
	useTempState(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	if err := processFeed(gofeed.NewParser(), srv.URL, FeedConfig{}, (&fakeChat{}).send); err == nil {
		t.Error("expected an error for a 404 feed")
	}
}

func TestAnnounceVersion(t *testing.T) {
	tests := []struct {
		name, last, latest string
		wantSent           bool
	}{
		{"newer dev build", "0.14.0-dev.1862+c96f9a017", "0.14.0-dev.1899+7185ccad1", true},
		{"same build", "0.14.0-dev.1862+c96f9a017", "0.14.0-dev.1862+c96f9a017", false},
		{"rolled back build", "0.14.0-dev.1862+c96f9a017", "0.14.0-dev.855+de1fb1990", false},
		{"release after dev", "0.14.0-dev.3462+edabcf619", "0.14.0", true},
		{"dev build of a finished release", "0.14.0", "0.14.0-dev.3470+711b0fef5", false},
		{"next development cycle", "0.14.0", "0.15.0-dev.10+214750fcf", true},
		{"first run", "", "0.14.0", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			useTempState(t)
			if err := setLastItem(ziglang.ZigLangVerionsURL, tt.last); err != nil {
				t.Fatal(err)
			}
			chat := &fakeChat{failAfter: 9}

			if err := announceVersion(tt.latest, chat.send); err != nil {
				t.Fatal(err)
			}

			if got := len(chat.sent) == 1; got != tt.wantSent {
				t.Errorf("sent = %v, want %v", got, tt.wantSent)
			}
			want := tt.last
			if tt.wantSent {
				want = tt.latest
			}
			if got, _ := getLastItem(ziglang.ZigLangVerionsURL); got != want {
				t.Errorf("stored %q, want %q", got, want)
			}
		})
	}
}
