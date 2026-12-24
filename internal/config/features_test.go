package config_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/obra/edition/internal/config"
)

func TestFeatureDefaults(t *testing.T) {
	clearEnv(t)
	t.Setenv("EDITION_LITELLM_API_KEY", "bridge-only-test-key")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	features := cfg.Features()
	if cfg.LunaRouteAPIKey != "" || cfg.ArchiveDir != "" || cfg.KarakeepURL != "" ||
		features.ListView || features.PinnedViews || features.StoryCopies || features.Intaked || features.IntakedRead || features.WeeklyBriefing || features.StoryGraph || features.SocialMostShared || features.StoryArchive || features.StoryArchiveFullText ||
		features.Exporters == nil || len(features.Exporters) != 0 || features.KarakeepMode != "" {
		t.Fatal("optional features must be disabled on a stock install")
	}
}

func TestWeeklyBriefingRequiresSubjectFollows(t *testing.T) {
	clearEnv(t)
	t.Setenv("EDITION_FEATURE_WEEKLY_BRIEFING", "true")
	cfg, err := config.Load()
	if err != nil || cfg.Features().WeeklyBriefing {
		t.Fatalf("briefing without subject follows: %v, %v", cfg.Features().WeeklyBriefing, err)
	}
	cfg.FeatureSubjectFollows = true
	cfg.FeatureFollowedUpdates = true
	cfg.FeatureTrackedUpdates = true
	cfg.FeatureStoryGraph = true
	cfg.FeatureStoryArchive = true
	if !cfg.Features().WeeklyBriefing {
		t.Fatal("briefing disabled with prerequisites enabled")
	}
}

func TestFeatureExporters(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings map[string]string
		want     string
	}{
		{"markdown", map[string]string{"EDITION_ARCHIVE_DIR": "/path"}, "markdown"},
		{"karakeep", map[string]string{"EDITION_KARAKEEP_URL": "https://karakeep.example", "EDITION_KARAKEEP_API_KEY": "test-key"}, "karakeep"},
		{"webhook", map[string]string{"EDITION_EXPORT_WEBHOOK_URL": "https://hook.example", "EDITION_EXPORT_WEBHOOK_SECRET": "test-secret"}, "webhook"},
		{"track only", map[string]string{"EDITION_FEATURE_STORY_ARCHIVE": "true"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("EDITION_FEATURE_SOCIAL_MOST_SHARED", "true")
			t.Setenv("EDITION_FEATURE_STORY_GRAPH", "true")
			t.Setenv("EDITION_FEATURE_LIST_VIEW", "true")
			t.Setenv("EDITION_FEATURE_STORY_COPIES", "true")
			t.Setenv("EDITION_ARCHIVE_FULL_TEXT", "true")
			for key, val := range tc.settings {
				t.Setenv(key, val)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			got := cfg.Features()
			if !got.ListView || !got.StoryCopies || !got.StoryGraph || !got.StoryArchive || !got.StoryArchiveFullText || !got.SocialMostShared ||
				strings.Join(got.Exporters, ",") != tc.want {
				t.Fatalf("Features() = %+v", got)
			}
			if tc.name == "karakeep" && got.KarakeepMode != "note" {
				t.Errorf("Karakeep mode = %q, want note", got.KarakeepMode)
			}
			body, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range tc.settings {
				if value != "true" && strings.Contains(string(body), value) {
					t.Fatal("features exposed a configuration value")
				}
			}
		})
	}
}

func TestFeatureValidation(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"EDITION_FEATURE_SOCIAL_MOST_SHARED", "sometimes"},
		{"EDITION_FEATURE_STORY_ARCHIVE", "sometimes"},
		{"EDITION_ARCHIVE_FULL_TEXT", "sometimes"},
		{"EDITION_KARAKEEP_MODE", "folder"},
		{"EDITION_EXPORT_WEBHOOK_URL", "/relative"},
		{"EDITION_EXPORT_WEBHOOK_URL", "ftp://example.org"},
		{"EDITION_EXPORT_WEBHOOK_URL", "https:///path"},
		{"EDITION_FEATURE_INTAKED", "sometimes"},
		{"EDITION_FEATURE_KARAKEEP_ARCHIVE_READ", "sometimes"},
		{"EDITION_FEATURE_KARAKEEP_NOTES", "sometimes"},
		{"EDITION_FEATURE_PINNED_VIEWS", "sometimes"},
		{"EDITION_INTAKED_URL", "intaked.example"},
		{"EDITION_INTAKED_URL", "https://user:pass@intaked.example"},
	} {
		t.Run(tc.key+"/"+tc.value, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(tc.key, tc.value)
			if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("Load error = %v, want validation failure for %s", err, tc.key)
			}
		})
	}
}

// Sending needs the switch, story copies, an address and a key.
func TestFeatureIntaked(t *testing.T) {
	all := map[string]string{
		"EDITION_FEATURE_INTAKED": "true", "EDITION_FEATURE_STORY_COPIES": "true", "EDITION_FEATURE_STORY_ARCHIVE": "true",
		"EDITION_INTAKED_URL": "https://intaked.example/", "EDITION_INTAKED_AUTH_TOKEN": "test-key",
	}
	for _, missing := range []string{"", "EDITION_FEATURE_INTAKED", "EDITION_FEATURE_STORY_COPIES", "EDITION_INTAKED_URL", "EDITION_INTAKED_AUTH_TOKEN"} {
		clearEnv(t)
		for key, value := range all {
			if key != missing {
				t.Setenv(key, value)
			}
		}
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Features().Intaked; got != (missing == "") {
			t.Errorf("without %q Intaked = %v", missing, got)
		}
		wantRead := missing != "EDITION_FEATURE_INTAKED" && missing != "EDITION_INTAKED_URL"
		if got := cfg.Features().IntakedRead; got != wantRead {
			t.Errorf("without %q IntakedRead = %v, want %v", missing, got, wantRead)
		}
		if missing == "" && cfg.IntakedURL != "https://intaked.example" {
			t.Errorf("IntakedURL = %q", cfg.IntakedURL)
		}
	}
}

// Each Karakeep reading feature needs its own switch, an address and a key.
func TestFeatureKarakeepReading(t *testing.T) {
	enabled := map[string]func(config.Features) bool{
		"EDITION_FEATURE_KARAKEEP_ARCHIVE_READ": func(f config.Features) bool { return f.KarakeepArchiveRead },
		"EDITION_FEATURE_KARAKEEP_NOTES":        func(f config.Features) bool { return f.KarakeepNotes },
	}
	for flag, on := range enabled {
		all := map[string]string{
			flag:                       "true",
			"EDITION_KARAKEEP_URL":     "https://karakeep.example",
			"EDITION_KARAKEEP_API_KEY": "test-key",
		}
		for _, missing := range []string{"", flag, "EDITION_KARAKEEP_URL", "EDITION_KARAKEEP_API_KEY"} {
			clearEnv(t)
			for key, value := range all {
				if key != missing {
					t.Setenv(key, value)
				}
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			features := cfg.Features()
			if got := on(features); got != (missing == "") {
				t.Errorf("without %q %s = %v", missing, flag, got)
			}
			if features.KarakeepArchiveRead && features.KarakeepNotes {
				t.Errorf("%s turned both features on", flag)
			}
		}
	}
}
