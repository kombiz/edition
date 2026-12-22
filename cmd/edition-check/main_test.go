package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/obra/edition/internal/api"
	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/db"
	"github.com/obra/edition/internal/service"
)

const testToken = "ed_private-token"

// briefingJSON encodes stories with the server's own response type, so a
// renamed or removed field breaks these tests.
func briefingJSON(t *testing.T, stories ...service.WeeklyBriefingStory) string {
	t.Helper()
	raw, err := json.Marshal(service.WeeklyBriefing{Stories: append([]service.WeeklyBriefingStory{}, stories...)})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func story(kind string, id int64) service.WeeklyBriefingStory {
	return service.WeeklyBriefingStory{
		Kind: kind, ID: id, Subjects: []string{"private-subject"}, Headline: "private-headline",
		Excerpt: "private-excerpt", SourceURL: "https://private-source.example/", SourceName: "private-name",
		Discussion: []service.WeeklyBriefingDiscussion{{URL: "https://private-post.example/", Handle: "private-handle"}},
	}
}

func TestCheckWeeklyBriefing(t *testing.T) {
	valid := briefingJSON(t, story("article", 7), story("cluster", 7), story("cluster", 8))
	for _, tc := range []struct {
		name   string
		status int
		body   string
		pass   bool
		want   string
	}{
		{"valid, same ID in two kinds", 200, valid, true,
			"request: ok (HTTP 200)\nshape: ok\nstories: 3\nrepeated IDs: none\n"},
		{"empty", 200, briefingJSON(t), true,
			"request: ok (HTTP 200)\nshape: ok\nstories: 0\nrepeated IDs: none\n"},
		{"duplicate", 200, briefingJSON(t, story("article", 7), story("cluster", 9), story("article", 7), story("article", 7)), false,
			"request: ok (HTTP 200)\nshape: ok\nstories: 4\nrepeated IDs: article 7\n"},
		{"unauthorized", 401, `{"error":"private-error"}`, false, "request: failed (HTTP 401)\n"},
		{"redirect", 302, "", false, "request: failed (HTTP 302)\n"},
		{"not JSON", 200, "<html>private-page</html>", false,
			"request: ok (HTTP 200)\nshape: failed (not a JSON briefing)\n"},
		{"trailing data", 200, valid + valid, false,
			"request: ok (HTTP 200)\nshape: failed (not a JSON briefing)\n"},
		{"null stories", 200, `{"stories":null}`, false,
			"request: ok (HTTP 200)\nshape: failed (stories is not a list)\n"},
		{"wrong type", 200, strings.Replace(valid, `"private-headline"`, `12345`, 1), false,
			"request: ok (HTTP 200)\nshape: failed (headline has the wrong type)\n"},
		{"missing field", 200, strings.Replace(valid, `"source_url"`, `"other"`, 1), false,
			"request: ok (HTTP 200)\nshape: failed (story 1: missing or invalid source_url)\n"},
		{"unknown kind", 200, strings.Replace(valid, `"cluster"`, `"private-kind"`, 1), false,
			"request: ok (HTTP 200)\nshape: failed (story 2: missing or invalid kind)\n"},
		{"no subjects", 200, strings.Replace(valid, `["private-subject"]`, `[]`, 1), false,
			"request: ok (HTTP 200)\nshape: failed (story 1: missing or invalid subjects)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/weekly-briefing" || r.Header.Get("Authorization") != "Bearer "+testToken {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if tc.status == http.StatusFound {
					w.Header().Set("Location", "/elsewhere")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()

			var out bytes.Buffer
			pass := checkWeeklyBriefing(context.Background(), server.URL, testToken, &out)
			if pass != tc.pass || out.String() != tc.want {
				t.Fatalf("pass = %v, report:\n%s\nwant pass = %v, report:\n%s", pass, &out, tc.pass, tc.want)
			}
			if strings.Contains(out.String(), "private") {
				t.Fatalf("report leaks content:\n%s", &out)
			}
		})
	}
}

// TestRunThroughDeviceApproval drives the real router: sign-in request, owner
// decision, token exchange, and the protected briefing route.
func TestRunThroughDeviceApproval(t *testing.T) {
	for _, tc := range []struct {
		name    string
		approve bool
		want    string
	}{
		{"approved", true, "request: ok (HTTP 200)\nshape: ok\nstories: 0\nrepeated IDs: none\n"},
		{"denied", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := db.NewTestDB(t)
			tokens := service.NewTokenService(d)
			clock := time.Now()
			device := service.NewDeviceAuthService(d, tokens, "https://edition.example").
				WithClock(func() time.Time { return clock })
			auth, err := api.NewAuthManager("test-password", "", "test-secret")
			if err != nil {
				t.Fatal(err)
			}
			features := config.Features{SubjectFollows: true, WeeklyBriefing: true}
			server := httptest.NewServer(api.NewRouter(api.RouterDeps{
				Auth: auth.WithTokenVerifier(tokens), DeviceAuth: device, Features: features,
				Stream: service.NewStreamService(d).WithFeatures(features),
			}))
			defer server.Close()

			var stdout, stderr bytes.Buffer
			sleep := func(ctx context.Context, wait time.Duration) error {
				clock = clock.Add(wait)
				code := regexp.MustCompile(`code=([A-Z0-9-]+)`).FindStringSubmatch(stderr.String())
				if code == nil {
					t.Fatalf("no approval link shown before waiting:\n%s", &stderr)
				}
				_, _, err := device.Approve(ctx, code[1], nil, tc.approve)
				return err
			}
			if pass := run(context.Background(), server.URL, &stdout, &stderr, sleep); pass != tc.approve {
				t.Fatalf("pass = %v\n%s%s", pass, &stdout, &stderr)
			}
			if stdout.String() != tc.want {
				t.Fatalf("report:\n%s\nwant:\n%s", &stdout, tc.want)
			}
			if strings.Contains(stdout.String()+stderr.String(), "ed_") {
				t.Fatal("output contains the API token")
			}
			if named := strings.Contains(stderr.String(), "Revoke"); named != tc.approve {
				t.Fatalf("revoke reminder shown = %v\n%s", named, &stderr)
			}
		})
	}
}
