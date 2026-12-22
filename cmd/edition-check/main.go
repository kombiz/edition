// Command edition-check verifies GET /api/weekly-briefing on a running Edition
// server. It signs in through the browser-approved device flow, keeps the API
// token in memory only, and reports no story content.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"time"
)

const clientName = "Weekly briefing check (one-off)"

// httpClient reports redirects as failures instead of following them.
var httpClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type sleeper func(context.Context, time.Duration) error

func main() {
	baseURL := flag.String("url", "https://edition.onlyarag.com", "Edition server URL")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if !run(ctx, strings.TrimRight(*baseURL, "/"), os.Stdout, os.Stderr, sleepContext) {
		stop()
		os.Exit(1)
	}
}

func sleepContext(ctx context.Context, wait time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}

// run signs in, checks the briefing, and reports whether every check passed.
func run(ctx context.Context, baseURL string, stdout, stderr io.Writer, sleep sleeper) bool {
	token, err := deviceToken(ctx, baseURL, stderr, sleep)
	if err != nil {
		fmt.Fprintf(stderr, "sign-in failed: %v\n", err)
		return false
	}
	pass := checkWeeklyBriefing(ctx, baseURL, token, stdout)
	fmt.Fprintf(stderr, "Revoke %q in Settings, Capture, API tokens. This check did not store the token.\n", clientName)
	return pass
}

// deviceToken runs the RFC 8628 flow and returns the token without storing it.
func deviceToken(ctx context.Context, baseURL string, stderr io.Writer, sleep sleeper) (string, error) {
	status, body, err := request(ctx, http.MethodPost, baseURL+"/api/auth/device/start", "", map[string]string{"client_name": clientName})
	if err != nil {
		return "", err
	}
	var start struct {
		DeviceCode string `json:"device_code"`
		URL        string `json:"verification_uri_complete"`
		Interval   int    `json:"interval"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &start) != nil || start.DeviceCode == "" {
		return "", fmt.Errorf("could not start device approval (HTTP %d)", status)
	}
	fmt.Fprintf(stderr, "Approve %q within 10 minutes: %s\n", clientName, start.URL)

	interval := time.Duration(max(start.Interval, 1)) * time.Second
	for {
		if err := sleep(ctx, interval); err != nil {
			return "", err
		}
		status, body, err := request(ctx, http.MethodPost, baseURL+"/api/auth/device/token", "", map[string]string{"device_code": start.DeviceCode})
		if err != nil {
			return "", err
		}
		var reply struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
		}
		_ = json.Unmarshal(body, &reply)
		switch {
		case status == http.StatusOK && reply.AccessToken != "":
			return reply.AccessToken, nil
		case reply.Error == "authorization_pending":
		case reply.Error == "slow_down":
			interval += 5 * time.Second
		case reply.Error == "access_denied" || reply.Error == "expired_token":
			return "", errors.New(reply.Error)
		default:
			return "", fmt.Errorf("token request returned HTTP %d", status)
		}
	}
}

func request(ctx context.Context, method, url, token string, payload any) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return resp.StatusCode, raw, err
}

// briefingStory uses pointers so a missing field differs from an empty one.
type briefingStory struct {
	Kind       string   `json:"kind"`
	ID         int64    `json:"id"`
	Subjects   []string `json:"subjects"`
	Headline   *string  `json:"headline"`
	Excerpt    string   `json:"excerpt"`
	SourceURL  *string  `json:"source_url"`
	SourceName *string  `json:"source_name"`
	Discussion []struct {
		URL    *string `json:"url"`
		Handle *string `json:"handle"`
	} `json:"discussion"`
}

// checkWeeklyBriefing prints the report and returns whether every line passed.
// An empty briefing passes. Failures name fields, never their values.
func checkWeeklyBriefing(ctx context.Context, baseURL, token string, stdout io.Writer) bool {
	status, body, err := request(ctx, http.MethodGet, baseURL+"/api/weekly-briefing", token, nil)
	if err != nil {
		fmt.Fprintf(stdout, "request: failed (%v)\n", err)
		return false
	}
	if status != http.StatusOK {
		fmt.Fprintf(stdout, "request: failed (HTTP %d)\n", status)
		return false
	}
	fmt.Fprintf(stdout, "request: ok (HTTP %d)\n", status)

	stories, err := parseBriefing(body)
	if err != nil {
		fmt.Fprintf(stdout, "shape: failed (%v)\n", err)
		return false
	}
	fmt.Fprintf(stdout, "shape: ok\nstories: %d\n", len(stories))

	seen := map[string]int{}
	var repeated []string
	for _, story := range stories {
		key := fmt.Sprintf("%s %d", story.Kind, story.ID)
		if seen[key]++; seen[key] == 2 {
			repeated = append(repeated, key)
		}
	}
	if len(repeated) > 0 {
		fmt.Fprintf(stdout, "repeated IDs: %s\n", strings.Join(repeated, ", "))
		return false
	}
	fmt.Fprintln(stdout, "repeated IDs: none")
	return true
}

func parseBriefing(body []byte) ([]briefingStory, error) {
	var briefing struct {
		Stories []briefingStory `json:"stories"`
	}
	if err := json.Unmarshal(body, &briefing); err != nil {
		var wrongType *json.UnmarshalTypeError
		if errors.As(err, &wrongType) && wrongType.Field != "" {
			// Go versions differ on list indexes in the path. Keep the field name.
			field := wrongType.Field[strings.LastIndex(wrongType.Field, ".")+1:]
			return nil, fmt.Errorf("%s has the wrong type", field)
		}
		return nil, errors.New("not a JSON briefing")
	}
	if briefing.Stories == nil {
		return nil, errors.New("stories is not a list")
	}
	for i, story := range briefing.Stories {
		field := ""
		switch {
		case story.Kind != "article" && story.Kind != "cluster":
			field = "kind"
		case story.ID <= 0:
			field = "id"
		case len(story.Subjects) == 0 || slices.Contains(story.Subjects, ""):
			field = "subjects"
		case story.Headline == nil:
			field = "headline"
		case story.SourceURL == nil:
			field = "source_url"
		case story.SourceName == nil:
			field = "source_name"
		}
		for _, post := range story.Discussion {
			if post.URL == nil || post.Handle == nil {
				field = "discussion"
			}
		}
		if field != "" {
			return nil, fmt.Errorf("story %d: missing or invalid %s", i+1, field)
		}
	}
	return briefing.Stories, nil
}
