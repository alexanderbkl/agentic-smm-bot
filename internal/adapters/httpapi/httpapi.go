// Package httpapi is the REST driving adapter for the Next.js web
// frontend: it exposes application.WebUseCase over HTTP/JSON under
// /api/v1, authenticated with either the JWT issued by
// internal/adapters/auth after a one-time Telegram login link is redeemed
// (see application.WebUseCase.ExchangeLoginToken) or a personal API token
// (see application.APITokenUseCase) for external integrations. It is the HTTP counterpart
// of internal/adapters/telegram, which drives the same business rules
// (application.BotUseCase) from Telegram updates instead.
package httpapi

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
)

// Server wires application.WebUseCase and an auth.TokenIssuer into a
// net/http handler implementing every /api/v1 route described in the
// repository's web frontend architecture (see the httpapi_test.go /
// ENDPOINTS.md documentation for the exact request/response contract).
type Server struct {
	webUseCase *application.WebUseCase
	tokens     *auth.TokenIssuer
	// corsOrigin, when non-empty, is echoed back as
	// Access-Control-Allow-Origin so the Next.js frontend (served from a
	// different origin in development) can call these endpoints from a
	// browser. Empty disables CORS headers entirely.
	corsOrigin string
	// apiTokens, when set, enables personal API token authentication and
	// the /api/v1/settings/tokens management routes.
	apiTokens *application.APITokenUseCase
	// telegramBotToken, when set, enables POST /api/v1/auth/telegram
	// (Telegram Login Widget); the widget payload is signed with it.
	telegramBotToken string
	// videoStudio, when set, enables the /api/v1/video-projects routes.
	videoStudio *application.VideoStudio
	// billing, when set, enables card top-ups through Stripe Checkout
	// (POST /api/v1/billing/checkout) and the Stripe webhook.
	billing *application.Billing
}

// NewServer constructs a Server. corsOrigin may be empty to disable CORS.
func NewServer(webUseCase *application.WebUseCase, tokens *auth.TokenIssuer, corsOrigin string) *Server {
	return &Server{webUseCase: webUseCase, tokens: tokens, corsOrigin: corsOrigin}
}

// SetAPITokens enables personal API token authentication (see auth()) and
// the /api/v1/settings/tokens management routes.
func (s *Server) SetAPITokens(apiTokens *application.APITokenUseCase) {
	s.apiTokens = apiTokens
}

// SetVideoStudio enables the Video Studio REST + media routes.
func (s *Server) SetVideoStudio(studio *application.VideoStudio) {
	s.videoStudio = studio
}

// SetTelegramLogin enables Telegram Login Widget sign-in using the bot token
// that is linked to the website via BotFather /setdomain.
func (s *Server) SetTelegramLogin(botToken string) {
	s.telegramBotToken = botToken
}

// SetBilling enables card top-ups through Stripe Checkout.
func (s *Server) SetBilling(billing *application.Billing) {
	s.billing = billing
}

// Handler returns the fully-routed http.Handler for this Server, ready to
// be passed to http.Server.Handler (see cmd/webapi/main.go).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Unauthenticated.
	mux.HandleFunc("POST /api/v1/auth/exchange", s.handleAuthExchange)
	mux.HandleFunc("POST /api/v1/auth/telegram", s.handleAuthTelegram)
	mux.HandleFunc("GET /api/v1/healthz", s.handleHealthz)

	// Card billing. Checkout needs a logged-in user; the webhook cannot
	// (Stripe has no bearer token) so it is authenticated by Stripe's HMAC
	// signature instead, verified in application.Billing.HandleWebhook.
	if s.billing != nil {
		mux.Handle("POST /api/v1/billing/checkout", s.auth(s.handleCreateCheckout))
		mux.HandleFunc("POST /api/v1/billing/webhook", s.handleStripeWebhook)
	}

	// Authenticated JSON API.
	mux.Handle("GET /api/v1/clients", s.auth(s.handleListClients))
	mux.Handle("POST /api/v1/clients", s.auth(s.handleCreateClient))
	mux.Handle("GET /api/v1/clients/{id}", s.auth(s.handleGetClient))
	mux.Handle("PUT /api/v1/clients/{id}", s.auth(s.handleUpdateClient))
	mux.Handle("DELETE /api/v1/clients/{id}", s.auth(s.handleDeleteClient))
	mux.Handle("GET /api/v1/clients/{id}/content-sessions", s.auth(s.handleListContentSessions))
	mux.Handle("GET /api/v1/clients/{id}/content-sessions/{sessionID}", s.auth(s.handleGetContentSession))
	mux.Handle("PUT /api/v1/clients/{id}/instagram", s.auth(s.handleConnectInstagram))
	mux.Handle("POST /api/v1/clients/{id}/tiktok/authorize", s.auth(s.handleTikTokAuthorize))
	mux.Handle("POST /api/v1/clients/{id}/linkedin/authorize", s.auth(s.handleLinkedInAuthorize))
	mux.Handle("GET /api/v1/integrations", s.auth(s.handleGetIntegrations))

	mux.Handle("POST /api/v1/llm/post-ideas", s.auth(s.handlePostIdeas))
	mux.Handle("POST /api/v1/llm/post-ideas/modify", s.auth(s.handleModifyPostIdea))
	mux.Handle("POST /api/v1/llm/newsjack-ideas", s.auth(s.handleNewsjackIdeas))
	mux.Handle("POST /api/v1/llm/roast", s.auth(s.handleRoast))

	mux.Handle("POST /api/v1/posts/bulk-plan", s.auth(s.handleStartBulkPlan))
	mux.Handle("GET /api/v1/posts/bulk-plan/{job_id}", s.auth(s.handleGetBulkPlan))

	mux.Handle("GET /api/v1/posts", s.auth(s.handleListPosts))
	mux.Handle("POST /api/v1/posts", s.auth(s.handleCreatePost))
	mux.Handle("GET /api/v1/posts/{id}", s.auth(s.handleGetPost))
	mux.Handle("PUT /api/v1/posts/{id}", s.auth(s.handleUpdatePost))
	mux.Handle("DELETE /api/v1/posts/{id}", s.auth(s.handleDeletePost))
	mux.Handle("POST /api/v1/posts/{id}/publish", s.auth(s.handlePublishPost))
	mux.Handle("POST /api/v1/posts/{id}/schedule", s.auth(s.handleSchedulePost))
	mux.Handle("POST /api/v1/posts/{id}/media", s.auth(s.handleUploadPostMedia))
	mux.Handle("POST /api/v1/posts/{id}/media/regenerate", s.auth(s.handleRegeneratePostMedia))
	mux.Handle("POST /api/v1/posts/{id}/text/rewrite", s.auth(s.handleRewritePostText))

	mux.Handle("POST /api/v1/content-plans", s.auth(s.handleCreateContentPlan))
	mux.Handle("GET /api/v1/content-plans", s.auth(s.handleListContentPlans))
	mux.Handle("GET /api/v1/content-plans/{id}", s.auth(s.handleGetContentPlan))
	mux.Handle("DELETE /api/v1/content-plans/{id}", s.auth(s.handleDeleteContentPlan))
	mux.Handle("PATCH /api/v1/content-plans/{id}/slots/{index}", s.auth(s.handleUpdateContentPlanSlot))
	mux.Handle("POST /api/v1/content-plans/{id}/generate", s.auth(s.handleGenerateContentPlan))
	mux.Handle("POST /api/v1/content-plans/{id}/slots/{index}/media", s.auth(s.handleUploadContentPlanSlotMedia))
	mux.Handle("POST /api/v1/content-plans/{id}/save", s.auth(s.handleSaveContentPlan))

	mux.Handle("POST /api/v1/images", s.auth(s.handleGenerateImage))
	mux.Handle("POST /api/v1/images/edit", s.auth(s.handleEditImage))
	mux.Handle("GET /api/v1/images", s.auth(s.handleListImages))
	mux.Handle("GET /api/v1/images/{id}", s.auth(s.handleGetImage))
	mux.Handle("POST /api/v1/images/{id}/keep", s.auth(s.handleKeepImage))
	mux.Handle("POST /api/v1/images/{id}/discard", s.auth(s.handleDiscardImage))

	mux.Handle("POST /api/v1/video-projects", s.auth(s.handleCreateVideoProject))
	mux.Handle("GET /api/v1/video-projects", s.auth(s.handleListVideoProjects))
	mux.Handle("GET /api/v1/video-projects/{id}", s.auth(s.handleGetVideoProject))
	mux.Handle("PATCH /api/v1/video-projects/{id}", s.auth(s.handleUpdateVideoProject))
	mux.Handle("DELETE /api/v1/video-projects/{id}", s.auth(s.handleDeleteVideoProject))
	mux.Handle("POST /api/v1/video-projects/{id}/shorts/{index}/renders", s.auth(s.handleRenderVideoShort))
	// Resumable, chunked source uploads; the web app uses these because a
	// single large request does not survive the Next.js proxy.
	mux.Handle("POST /api/v1/video-uploads", s.auth(s.handleCreateVideoUpload))
	mux.Handle("GET /api/v1/video-uploads/{id}", s.auth(s.handleGetVideoUpload))
	mux.Handle("PATCH /api/v1/video-uploads/{id}", s.auth(s.handleWriteVideoUploadChunk))
	mux.Handle("POST /api/v1/video-uploads/{id}/complete", s.auth(s.handleCompleteVideoUpload))
	mux.Handle("DELETE /api/v1/video-uploads/{id}", s.auth(s.handleDeleteVideoUpload))

	mux.Handle("POST /api/v1/videos", s.auth(s.handleGenerateVideo))
	mux.Handle("GET /api/v1/videos", s.auth(s.handleListVideos))
	mux.Handle("GET /api/v1/videos/{id}", s.auth(s.handleGetVideo))
	mux.Handle("POST /api/v1/videos/{id}/keep", s.auth(s.handleKeepVideo))
	mux.Handle("POST /api/v1/videos/{id}/discard", s.auth(s.handleDiscardVideo))

	// Authenticated media streaming. auth() also accepts ?access_token=
	// here since <img>/<video> tags cannot send an Authorization header.
	mux.Handle("GET /api/v1/me", s.auth(s.handleGetMe))
	mux.Handle("PUT /api/v1/me/settings", s.auth(s.handleUpdateSettings))
	mux.Handle("GET /api/v1/settings/options", s.auth(s.handleSettingsOptions))
	mux.Handle("GET /api/v1/settings/tokens", s.auth(sessionOnly(s.handleListAPITokens)))
	mux.Handle("POST /api/v1/settings/tokens", s.auth(sessionOnly(s.handleCreateAPIToken)))
	mux.Handle("DELETE /api/v1/settings/tokens/{id}", s.auth(sessionOnly(s.handleRevokeAPIToken)))
	mux.Handle("GET /api/v1/usage", s.auth(s.handleGetUsage))
	mux.Handle("GET /api/v1/pricing-matrix", s.auth(s.handlePricingMatrix))
	mux.Handle("GET /api/v1/referral", s.auth(s.handleGetReferral))
	mux.Handle("POST /api/v1/referral/redeem", s.auth(s.handleRedeemReferral))
	mux.Handle("GET /api/v1/admin/users", s.auth(s.handleAdminListUsers))
	mux.Handle("PUT /api/v1/admin/users/{id}/credit", s.auth(s.handleAdminSetCredit))
	mux.Handle("PUT /api/v1/admin/users/{id}/role", s.auth(s.handleAdminSetRole))

	// AI console. The allowlist is checked in the application layer; every
	// route is authenticated first so an anonymous request learns nothing.
	mux.Handle("GET /api/v1/ai/console", s.auth(s.handleAIConsoleState))
	mux.Handle("POST /api/v1/ai/console/messages", s.auth(s.handleAIConsoleAsk))
	mux.Handle("POST /api/v1/ai/console/actions/{id}", s.auth(s.handleAIConsoleDecide))
	mux.Handle("DELETE /api/v1/ai/console", s.auth(s.handleAIConsoleReset))

	mux.Handle("GET /api/v1/media/images/{id}", s.auth(s.handleMediaImage))
	mux.Handle("GET /api/v1/media/videos/{id}", s.auth(s.handleMediaVideo))
	mux.Handle("GET /api/v1/media/video-projects/{id}/{kind}", s.auth(s.handleVideoProjectMedia))

	return s.withCORS(mux)
}

// withCORS wraps next with permissive-but-scoped CORS headers when
// corsOrigin is configured, and answers CORS preflight (OPTIONS) requests
// directly.
func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.corsOrigin != "" {
			w.Header().Set("Access-Control-Allow-Origin", s.corsOrigin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// --- JSON helpers ---------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("httpapi: encode response: %v", err)
	}
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}
