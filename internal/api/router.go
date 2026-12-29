package api

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/obra/edition/internal/config"
	"github.com/obra/edition/internal/service"
)

// maxJSONBodyBytes bounds every JSON request body.
const maxJSONBodyBytes = 2 << 20

// RouterDeps holds the collaborators the JSON API serves from. Auth may be
// nil, which means authentication is disabled.
type RouterDeps struct {
	Auth                 *AuthManager
	AuthService          *service.AuthService
	Passkeys             *service.PasskeyService
	DeviceAuth           *service.DeviceAuthService
	LoginLimiter         *RateLimiter
	PasskeyBeginLimiter  *RateLimiter
	DeviceStartLimiter   *RateLimiter
	DeviceTokenLimiter   *RateLimiter
	DeviceApproveLimiter *RateLimiter
	Stream               *service.StreamService
	Mutations            *service.MutationService
	Feeds                *service.FeedService
	Topics               *service.TopicService
	Editions             *service.EditionService
	Coverage             *service.CoverageService
	Prompts              *service.PromptService
	Saved                *service.SavedService
	Search               *service.SearchService
	Tokens               *service.TokenService
	SocialBrief          *service.SocialBriefService
	Social               *service.SocialService
	Archive              *service.ArchiveService
	Enrichment           *service.EnrichmentService
	Features             config.Features
	StoryCopies          *service.StoryCopyService
	Intaked              *service.IntakedSender
	IntakedReader        *service.IntakedReader
	KarakeepNotes        *service.KarakeepNotesReader
	OIDC                 *OIDCLogin
	SPAFS                fs.FS
}

// handlers serves the protectable JSON API routes.
type handlers struct {
	auth                 *AuthManager
	authService          *service.AuthService
	passkeys             *service.PasskeyService
	deviceAuth           *service.DeviceAuthService
	loginLimiter         *RateLimiter
	passkeyBeginLimiter  *RateLimiter
	deviceStartLimiter   *RateLimiter
	deviceTokenLimiter   *RateLimiter
	deviceApproveLimiter *RateLimiter
	stream               *service.StreamService
	mutations            *service.MutationService
	feeds                *service.FeedService
	topics               *service.TopicService
	editions             *service.EditionService
	coverage             *service.CoverageService
	prompts              *service.PromptService
	saved                *service.SavedService
	searchService        *service.SearchService
	tokens               *service.TokenService
	socialBrief          *service.SocialBriefService
	social               *service.SocialService
	archive              *service.ArchiveService
	enrichment           *service.EnrichmentService
	features             config.Features
	storyCopies          *service.StoryCopyService
	intaked              *service.IntakedSender
	intakedReader        *service.IntakedReader
	karakeepNotes        *service.KarakeepNotesReader
}

// NewRouter mounts Edition's JSON API and the SPA fallback on a ServeMux.
// Each protected route is wrapped with RequireAuth individually so public
// endpoints and future protocol adapters stay independently mountable.
func NewRouter(deps RouterDeps) http.Handler {
	auth := deps.Auth
	if auth == nil {
		auth, _ = NewAuthManager("", "", "")
	}

	h := &handlers{
		auth:                 auth,
		authService:          deps.AuthService,
		passkeys:             deps.Passkeys,
		deviceAuth:           deps.DeviceAuth,
		loginLimiter:         deps.LoginLimiter,
		passkeyBeginLimiter:  deps.PasskeyBeginLimiter,
		deviceStartLimiter:   deps.DeviceStartLimiter,
		deviceTokenLimiter:   deps.DeviceTokenLimiter,
		deviceApproveLimiter: deps.DeviceApproveLimiter,
		stream:               deps.Stream,
		mutations:            deps.Mutations,
		feeds:                deps.Feeds,
		topics:               deps.Topics,
		editions:             deps.Editions,
		coverage:             deps.Coverage,
		prompts:              deps.Prompts,
		saved:                deps.Saved,
		searchService:        deps.Search,
		tokens:               deps.Tokens,
		socialBrief:          deps.SocialBrief,
		social:               deps.Social,
		archive:              deps.Archive,
		enrichment:           deps.Enrichment,
		features:             deps.Features,
		storyCopies:          deps.StoryCopies,
		intaked:              deps.Intaked,
		intakedReader:        deps.IntakedReader,
		karakeepNotes:        deps.KarakeepNotes,
	}
	mux := http.NewServeMux()

	// Public routes.
	mux.HandleFunc("POST /share", receiveShare)
	mux.HandleFunc("GET /api/health", h.health)
	mux.HandleFunc("GET /api/auth/status", auth.StatusHandler())
	mux.HandleFunc("POST /api/auth/login", auth.LoginHandler())
	mux.HandleFunc("POST /api/auth/logout", auth.LogoutHandler())
	mux.HandleFunc("POST /api/auth/setup", h.setup)
	mux.HandleFunc("POST /api/auth/passkey/login/begin", h.beginPasskeyLogin)
	mux.HandleFunc("POST /api/auth/passkey/login/finish", h.finishPasskeyLogin)
	mux.HandleFunc("POST /api/auth/device/start", h.deviceAuthStart)
	mux.HandleFunc("POST /api/auth/device/token", h.deviceAuthToken)
	if deps.OIDC != nil {
		mux.HandleFunc("GET /api/auth/oidc/login", deps.OIDC.LoginHandler())
		mux.HandleFunc("GET /api/auth/oidc/callback", deps.OIDC.CallbackHandler())
	}

	// Protected routes. RequireAuth wraps each handler rather than the whole
	// mux so public paths keep working and protocol adapters can mount on
	// their own subtrees later.
	mux.Handle("GET /api/features", auth.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		features := h.features
		if features.Exporters == nil {
			features.Exporters = []string{}
		}
		WriteJSON(w, http.StatusOK, features)
	})))
	mux.Handle("GET /api/sidebar", auth.RequireAuth(http.HandlerFunc(h.sidebar)))
	mux.Handle("GET /api/sync", auth.RequireAuth(http.HandlerFunc(h.syncSnapshot)))
	h.registerReader(mux)
	mux.Handle("POST /api/offline/topics", auth.RequireAuth(http.HandlerFunc(h.offlineTopics)))
	mux.Handle("GET /api/offline/topics/{id}", auth.RequireAuth(http.HandlerFunc(h.offlineTopic)))
	mux.Handle("GET /api/offline/paper", auth.RequireAuth(http.HandlerFunc(h.offlinePaper)))
	mux.Handle("GET /api/offline/sync", auth.RequireAuth(http.HandlerFunc(h.offlineSync)))
	mux.Handle("GET /api/offline/images/{id}", auth.RequireAuth(http.HandlerFunc(h.offlineImage)))
	mux.Handle("GET /api/offline/articles/{id}", auth.RequireAuth(http.HandlerFunc(h.offlineArticle)))
	mux.Handle("POST /api/offline/revalidate", auth.RequireAuth(http.HandlerFunc(h.offlineRevalidate)))
	mux.Handle("POST /api/offline/read", auth.RequireAuth(http.HandlerFunc(h.offlineRead)))
	mux.Handle("GET /api/stream", auth.RequireAuth(http.HandlerFunc(h.streamPage)))
	mux.Handle("GET /api/search", auth.RequireAuth(http.HandlerFunc(h.search)))
	mux.Handle("GET /api/articles/{id}", auth.RequireAuth(http.HandlerFunc(h.article)))
	mux.Handle("POST /api/articles/{id}/read", auth.RequireAuth(http.HandlerFunc(h.articleRead)))
	mux.Handle("POST /api/articles/{id}/save", auth.RequireAuth(http.HandlerFunc(h.articleSave)))
	mux.Handle("POST /api/articles/read-bulk", auth.RequireAuth(http.HandlerFunc(h.articlesReadBulk)))
	mux.Handle("POST /api/clusters/{id}/read", auth.RequireAuth(http.HandlerFunc(h.clusterRead)))
	mux.Handle("POST /api/stream/mark-all-read", auth.RequireAuth(http.HandlerFunc(h.markAllRead)))
	mux.Handle("POST /api/feedback", auth.RequireAuth(http.HandlerFunc(h.feedback)))
	mux.Handle("GET /api/feeds", auth.RequireAuth(http.HandlerFunc(h.listFeeds)))
	mux.Handle("POST /api/feeds", auth.RequireAuth(http.HandlerFunc(h.createFeed)))
	mux.Handle("POST /api/feeds/discover", auth.RequireAuth(http.HandlerFunc(h.discoverFeeds)))
	mux.Handle("POST /api/feeds/opml", auth.RequireAuth(http.HandlerFunc(h.importOPML)))
	mux.Handle("GET /api/feeds/opml", auth.RequireAuth(http.HandlerFunc(h.exportOPML)))
	mux.Handle("PATCH /api/feeds/{id}", auth.RequireAuth(http.HandlerFunc(h.updateFeed)))
	mux.Handle("DELETE /api/feeds/{id}", auth.RequireAuth(http.HandlerFunc(h.deleteFeed)))
	if h.features.SubjectFollows {
		mux.Handle("GET /api/subject-follows", auth.RequireAuth(http.HandlerFunc(h.listSubjectFollows)))
		mux.Handle("PUT /api/subject-follows/{kind}/{key}", auth.RequireAuth(http.HandlerFunc(h.setSubjectFollow)))
		mux.Handle("DELETE /api/subject-follows/{kind}/{key}", auth.RequireAuth(http.HandlerFunc(h.setSubjectFollow)))
	}
	if h.features.WeeklyBriefing {
		mux.Handle("GET /api/weekly-briefing", auth.RequireAuth(http.HandlerFunc(h.weeklyBriefing)))
	}
	mux.Handle("GET /api/topics", auth.RequireAuth(http.HandlerFunc(h.listTopics)))
	mux.Handle("POST /api/topics", auth.RequireAuth(http.HandlerFunc(h.createTopic)))
	mux.Handle("POST /api/topics/preview", auth.RequireAuth(http.HandlerFunc(h.previewTopic)))
	mux.Handle("PATCH /api/topics/{id}", auth.RequireAuth(http.HandlerFunc(h.updateTopic)))
	mux.Handle("DELETE /api/topics/{id}", auth.RequireAuth(http.HandlerFunc(h.deleteTopic)))
	mux.Handle("GET /api/editions", auth.RequireAuth(http.HandlerFunc(h.listEditions)))
	mux.Handle("GET /api/editions/latest", auth.RequireAuth(http.HandlerFunc(h.latestEdition)))
	mux.Handle("GET /api/editions/{id}", auth.RequireAuth(http.HandlerFunc(h.editionByID)))
	mux.Handle("POST /api/editions/refresh", auth.RequireAuth(http.HandlerFunc(h.refreshEdition)))
	mux.Handle("GET /api/clusters/{id}/previous-coverage", auth.RequireAuth(http.HandlerFunc(h.clusterPreviousCoverage)))
	mux.Handle("GET /api/articles/{id}/previous-coverage", auth.RequireAuth(http.HandlerFunc(h.articlePreviousCoverage)))
	if h.features.PinnedViews {
		mux.Handle("GET /api/pinned-views", auth.RequireAuth(http.HandlerFunc(h.listPinnedViews)))
		mux.Handle("POST /api/pinned-views", auth.RequireAuth(http.HandlerFunc(h.pinView)))
		mux.Handle("DELETE /api/pinned-views/{id}", auth.RequireAuth(http.HandlerFunc(h.unpinView)))
	}
	if h.features.PersonalTags {
		mux.Handle("GET /api/tags", auth.RequireAuth(http.HandlerFunc(h.listPersonalTags)))
		mux.Handle("PUT /api/stories/{kind}/{id}/tags/{tag}", auth.RequireAuth(http.HandlerFunc(h.setPersonalTag)))
		mux.Handle("DELETE /api/stories/{kind}/{id}/tags/{tag}", auth.RequireAuth(http.HandlerFunc(h.setPersonalTag)))
	}
	if h.features.TagTaxonomy {
		mux.Handle("GET /api/settings/tag-review", auth.RequireAuth(http.HandlerFunc(h.tagReview)))
		mux.Handle("PUT /api/settings/tag-review/rule", auth.RequireAuth(http.HandlerFunc(h.saveTagRule)))
		mux.Handle("POST /api/settings/tag-review/finish", auth.RequireAuth(http.HandlerFunc(h.finishTagReview)))
	}
	mux.Handle("GET /api/settings/prompts", auth.RequireAuth(http.HandlerFunc(h.listPrompts)))
	mux.Handle("PUT /api/settings/prompts/{key}", auth.RequireAuth(http.HandlerFunc(h.updatePrompt)))
	mux.Handle("DELETE /api/settings/prompts/{key}", auth.RequireAuth(http.HandlerFunc(h.resetPrompt)))
	if h.features.StoryCopies {
		mux.Handle("POST /api/stories/{kind}/{id}/copies", auth.RequireAuth(http.HandlerFunc(h.saveStoryCopy)))
		mux.Handle("GET /api/copies", auth.RequireAuth(http.HandlerFunc(h.listStoryCopies)))
		mux.Handle("GET /api/copies/{id}", auth.RequireAuth(http.HandlerFunc(h.getStoryCopy)))
		mux.Handle("DELETE /api/copies/{id}", auth.RequireAuth(http.HandlerFunc(h.deleteStoryCopy)))
		if h.intaked != nil {
			mux.Handle("POST /api/copies/{id}/send", auth.RequireAuth(http.HandlerFunc(h.sendStoryCopy)))
			mux.Handle("DELETE /api/copies/{id}/send", auth.RequireAuth(http.HandlerFunc(h.removeStoryCopySend)))
			mux.Handle("GET /api/settings/intaked", auth.RequireAuth(http.HandlerFunc(h.getIntakedSettings)))
			mux.Handle("PUT /api/settings/intaked", auth.RequireAuth(http.HandlerFunc(h.saveIntakedSettings)))
		}
	}
	if h.intakedReader != nil {
		mux.Handle("GET /api/intaked/sources", auth.RequireAuth(http.HandlerFunc(h.intakedSources)))
		mux.Handle("GET /api/intaked/search", auth.RequireAuth(http.HandlerFunc(h.intakedSearch)))
		mux.Handle("GET /api/intaked/documents/{id}", auth.RequireAuth(http.HandlerFunc(h.intakedDocument)))
	}
	if h.karakeepNotes != nil {
		mux.Handle("GET /api/karakeep/articles/{id}", auth.RequireAuth(http.HandlerFunc(h.karakeepArticleNotes)))
	}
	mux.Handle("POST /api/saved", auth.RequireAuth(http.HandlerFunc(h.saveURL)))
	mux.Handle("PATCH /api/saved/{id}", auth.RequireAuth(http.HandlerFunc(h.updateSaved)))
	mux.Handle("POST /api/saved/{id}/refetch", auth.RequireAuth(http.HandlerFunc(h.refetchSaved)))
	mux.Handle("DELETE /api/saved/{id}", auth.RequireAuth(http.HandlerFunc(h.deleteSaved)))
	mux.Handle("GET /api/stories/{kind}/{id}/voices", auth.RequireAuth(http.HandlerFunc(h.storyVoices)))
	if h.features.AIHeadlines || h.features.AITags {
		mux.Handle("POST /api/stories/{kind}/{id}/enrich", auth.RequireAuth(http.HandlerFunc(h.enrichStory)))
	}
	if h.archive != nil {
		mux.Handle("GET /api/stories/{kind}/{id}/markdown", auth.RequireAuth(http.HandlerFunc(h.storyMarkdown)))
		mux.Handle("POST /api/stories/{kind}/{id}/track", auth.RequireAuth(http.HandlerFunc(h.trackStory)))
		mux.Handle("DELETE /api/stories/{kind}/{id}/track", auth.RequireAuth(http.HandlerFunc(h.untrackStory)))
		if h.features.TrackedUpdates {
			mux.Handle("POST /api/stories/{kind}/{id}/updates/seen", auth.RequireAuth(http.HandlerFunc(h.markStoryUpdatesSeen)))
		}
		mux.Handle("GET /api/tracked", auth.RequireAuth(http.HandlerFunc(h.listTrackedStories)))
		mux.Handle("POST /api/tracked/sync", auth.RequireAuth(http.HandlerFunc(h.syncTrackedStories)))
	}
	if h.features.SocialBrief && h.socialBrief != nil {
		mux.Handle("POST /api/social/brief", auth.RequireAuth(http.HandlerFunc(h.generateSocialBrief)))
	}
	mux.Handle("POST /api/social/ingest", auth.RequireAuth(http.HandlerFunc(h.ingestSocialPosts)))
	mux.Handle("GET /api/social/sources", auth.RequireSession(http.HandlerFunc(h.listSocialSources)))
	mux.Handle("POST /api/social/sources/bluesky", auth.RequireSession(http.HandlerFunc(h.connectBluesky)))
	mux.Handle("POST /api/social/sources/jsonfeed", auth.RequireSession(http.HandlerFunc(h.connectJSONFeed)))
	mux.Handle("POST /api/social/sources/feedback", auth.RequireSession(http.HandlerFunc(h.connectFeedback)))
	mux.Handle("PATCH /api/social/sources/{id}", auth.RequireSession(http.HandlerFunc(h.updateSocialSource)))
	mux.Handle("DELETE /api/social/sources/{id}", auth.RequireSession(http.HandlerFunc(h.disconnectSocialSource)))
	mux.Handle("POST /api/social/sources/{id}/sync", auth.RequireSession(http.HandlerFunc(h.syncSocialSource)))
	mux.Handle("POST /api/social/accounts/{id}/mute", auth.RequireSession(http.HandlerFunc(h.muteSocialAccount)))
	mux.Handle("POST /api/auth/password", auth.RequireSession(http.HandlerFunc(h.changePassword)))
	mux.Handle("POST /api/auth/logout-all", auth.RequireSession(http.HandlerFunc(h.logoutAll)))
	mux.Handle("POST /api/auth/passkey/register/begin", auth.RequireSession(http.HandlerFunc(h.beginPasskeyRegistration)))
	mux.Handle("POST /api/auth/passkey/register/finish", auth.RequireSession(http.HandlerFunc(h.finishPasskeyRegistration)))
	mux.Handle("GET /api/settings/passkeys", auth.RequireSession(http.HandlerFunc(h.listPasskeys)))
	mux.Handle("DELETE /api/settings/passkeys/{id}", auth.RequireSession(http.HandlerFunc(h.deletePasskey)))
	mux.Handle("GET /api/auth/device/lookup", auth.RequireSession(http.HandlerFunc(h.deviceAuthLookup)))
	mux.Handle("POST /api/auth/device/approve", auth.RequireSession(http.HandlerFunc(h.deviceAuthApprove)))
	mux.Handle("GET /api/settings/tokens", auth.RequireSession(http.HandlerFunc(h.listTokens)))
	mux.Handle("POST /api/settings/tokens", auth.RequireSession(http.HandlerFunc(h.createToken)))
	mux.Handle("DELETE /api/settings/tokens/{id}", auth.RequireSession(http.HandlerFunc(h.deleteToken)))

	// Unknown API paths always answer with a JSON 404; every other path is
	// the SPA's to resolve.
	mux.HandleFunc("/api", handleUnknownAPI)
	mux.HandleFunc("/api/", handleUnknownAPI)
	mux.Handle("/", SPAHandler(deps.SPAFS))

	return mux
}

// health reports server, database, and pipeline health without auth.
func (h *handlers) health(w http.ResponseWriter, r *http.Request) {
	status, err := h.feeds.GetHealth(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, status)
}

// handleUnknownAPI answers unrouted API requests with a JSON 404.
func handleUnknownAPI(w http.ResponseWriter, r *http.Request) {
	WriteError(w, http.StatusNotFound, "not found")
}

// decodeJSONBody decodes exactly one JSON value into dst, bounded in size and
// rejecting trailing JSON values. It writes a 400 response and reports false
// on failure.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(dst); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		WriteError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// writeServiceError maps domain sentinel errors onto the API's error
// envelope without leaking internal error text.
func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrUnauthorized):
		WriteError(w, http.StatusUnauthorized, "unauthorized")
	case errors.Is(err, service.ErrNotFound):
		WriteError(w, http.StatusNotFound, "not found")
	case errors.Is(err, service.ErrConflict):
		WriteError(w, http.StatusConflict, "conflict")
	case errors.Is(err, service.ErrStreamCursor):
		WriteError(w, http.StatusGone, "This reading session has expired. Refresh to continue.")
	case errors.Is(err, service.ErrInvalidInput):
		WriteError(w, http.StatusBadRequest, "invalid input")
	case errors.Is(err, service.ErrUnavailable):
		WriteError(w, http.StatusServiceUnavailable, "service unavailable")
	case errors.Is(err, service.ErrFeedDiscovery):
		slog.Error("api feed discovery error", "error", err)
		WriteError(w, http.StatusBadGateway, "Edition could not read this address. Check it and try again.")
	default:
		slog.Error("api internal error", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal server error")
	}
}

// pathID parses and validates the {id} path wildcard. It writes a 400
// response and reports false when the value is not a positive integer.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}
