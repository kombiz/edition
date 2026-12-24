package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

// Features reports the optional capabilities available to an authenticated reader.
type Features struct {
	ListView             bool     `json:"list_view"`
	StoryCopies          bool     `json:"story_copies"`
	Intaked              bool     `json:"intaked"`
	IntakedRead          bool     `json:"intaked_read"`
	WeeklyBriefing       bool     `json:"weekly_briefing"`
	TagTaxonomy          bool     `json:"tag_taxonomy"`
	SubjectFollows       bool     `json:"subject_follows"`
	FollowedUpdates      bool     `json:"followed_updates"`
	TrackedUpdates       bool     `json:"tracked_updates"`
	StoryGraph           bool     `json:"story_graph"`
	AIHeadlines          bool     `json:"ai_headlines"`
	AITags               bool     `json:"ai_tags"`
	PersonalTags         bool     `json:"personal_tags"`
	PinnedViews          bool     `json:"pinned_views"`
	SocialBrief          bool     `json:"social_brief"`
	SocialMostShared     bool     `json:"social_most_shared"`
	StoryArchive         bool     `json:"story_archive"`
	StoryArchiveFullText bool     `json:"story_archive_full_text"`
	Exporters            []string `json:"exporters"`
	KarakeepMode         string   `json:"karakeep_mode"`
	KarakeepArchiveRead  bool     `json:"karakeep_archive_read"`
	KarakeepNotes        bool     `json:"karakeep_notes"`
}

func (c Config) Features() Features {
	features := Features{
		ListView:         c.FeatureListView,
		PinnedViews:      c.FeaturePinnedViews,
		SocialBrief:      c.FeatureSocialBrief,
		SocialMostShared: c.FeatureSocialMostShared,
		AIHeadlines:      c.FeatureAIHeadlines,
		AITags:           c.FeatureAITags,
		StoryGraph:       c.FeatureStoryGraph,
		Exporters:        []string{},
	}
	if c.ArchiveDir != "" {
		features.Exporters = append(features.Exporters, "markdown")
	}
	if c.KarakeepURL != "" && c.KarakeepAPIKey != "" {
		features.Exporters = append(features.Exporters, "karakeep")
		features.KarakeepMode = "note"
		features.KarakeepArchiveRead = c.FeatureKarakeepReads
		features.KarakeepNotes = c.FeatureKarakeepNotes
		if c.KarakeepMode == "list" {
			features.KarakeepMode = "list"
		}
	}
	if c.ExportWebhookURL != "" {
		features.Exporters = append(features.Exporters, "webhook")
	}
	features.StoryArchive = c.FeatureStoryArchive || len(features.Exporters) > 0
	features.StoryCopies = c.FeatureStoryCopies && features.StoryArchive
	features.IntakedRead = c.FeatureIntaked && c.IntakedURL != ""
	features.Intaked = features.IntakedRead && features.StoryCopies && c.IntakedToken != ""
	features.TrackedUpdates = c.FeatureTrackedUpdates && features.StoryGraph && features.StoryArchive
	features.FollowedUpdates = c.FeatureFollowedUpdates && features.TrackedUpdates
	features.SubjectFollows = c.FeatureSubjectFollows && features.FollowedUpdates
	features.WeeklyBriefing = c.FeatureWeeklyBriefing && features.SubjectFollows
	features.PersonalTags = c.FeaturePersonalTags && features.AITags
	features.TagTaxonomy = c.FeatureTagTaxonomy && features.AITags
	features.StoryArchiveFullText = features.StoryArchive && c.ArchiveFullText
	return features
}

func (c *Config) loadFeatures() error {
	var err error
	if c.FeatureListView, err = boolEnv("EDITION_FEATURE_LIST_VIEW", false); err != nil {
		return err
	}
	if c.FeatureStoryCopies, err = boolEnv("EDITION_FEATURE_STORY_COPIES", false); err != nil {
		return err
	}
	if c.FeatureIntaked, err = boolEnv("EDITION_FEATURE_INTAKED", false); err != nil {
		return err
	}
	if c.FeatureKarakeepReads, err = boolEnv("EDITION_FEATURE_KARAKEEP_ARCHIVE_READ", false); err != nil {
		return err
	}
	if c.FeatureKarakeepNotes, err = boolEnv("EDITION_FEATURE_KARAKEEP_NOTES", false); err != nil {
		return err
	}
	if c.FeatureWeeklyBriefing, err = boolEnv("EDITION_FEATURE_WEEKLY_BRIEFING", false); err != nil {
		return err
	}
	if c.FeatureTagTaxonomy, err = boolEnv("EDITION_FEATURE_TAG_TAXONOMY", false); err != nil {
		return err
	}
	if c.FeatureSubjectFollows, err = boolEnv("EDITION_FEATURE_SUBJECT_FOLLOWS", false); err != nil {
		return err
	}
	if c.FeatureFollowedUpdates, err = boolEnv("EDITION_FEATURE_FOLLOWED_UPDATES", false); err != nil {
		return err
	}
	if c.FeatureTrackedUpdates, err = boolEnv("EDITION_FEATURE_TRACKED_UPDATES", false); err != nil {
		return err
	}
	if c.FeatureStoryGraph, err = boolEnv("EDITION_FEATURE_STORY_GRAPH", false); err != nil {
		return err
	}
	if c.FeatureAIHeadlines, err = boolEnv("EDITION_FEATURE_AI_HEADLINES", false); err != nil {
		return err
	}
	if c.FeatureAITags, err = boolEnv("EDITION_FEATURE_AI_TAGS", false); err != nil {
		return err
	}
	if c.FeaturePersonalTags, err = boolEnv("EDITION_FEATURE_PERSONAL_TAGS", false); err != nil {
		return err
	}
	if c.FeaturePinnedViews, err = boolEnv("EDITION_FEATURE_PINNED_VIEWS", false); err != nil {
		return err
	}
	if c.FeatureSocialBrief, err = boolEnv("EDITION_FEATURE_SOCIAL_BRIEF", false); err != nil {
		return err
	}
	if c.FeatureSocialMostShared, err = boolEnv("EDITION_FEATURE_SOCIAL_MOST_SHARED", false); err != nil {
		return err
	}
	if c.FeatureStoryArchive, err = boolEnv("EDITION_FEATURE_STORY_ARCHIVE", false); err != nil {
		return err
	}
	if c.ArchiveFullText, err = boolEnv("EDITION_ARCHIVE_FULL_TEXT", false); err != nil {
		return err
	}
	c.KarakeepMode = stringEnv("EDITION_KARAKEEP_MODE", "note")
	if c.KarakeepMode != "note" && c.KarakeepMode != "list" {
		return fmt.Errorf("EDITION_KARAKEEP_MODE must be note or list")
	}
	c.ExportWebhookURL = strings.TrimSpace(os.Getenv("EDITION_EXPORT_WEBHOOK_URL"))
	for name, value := range map[string]string{
		"EDITION_EXPORT_WEBHOOK_URL": c.ExportWebhookURL,
		"EDITION_INTAKED_URL":        c.IntakedURL,
	} {
		if value == "" {
			continue
		}
		endpoint, err := url.Parse(value)
		if err != nil || endpoint.Hostname() == "" || endpoint.User != nil ||
			(endpoint.Scheme != "http" && endpoint.Scheme != "https") {
			return fmt.Errorf("%s must be an absolute HTTP or HTTPS URL without userinfo", name)
		}
	}
	c.ExportWebhookSecret = os.Getenv("EDITION_EXPORT_WEBHOOK_SECRET")
	return nil
}
