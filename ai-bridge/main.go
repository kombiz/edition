package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

type config struct {
	Addr            string
	UpstreamBaseURL string
	APIKey          string
	EmbedModel      string
	DeciderModel    string
	LLMModel        string
	HTTPTimeout     time.Duration
}

func loadConfig() config {
	return config{
		Addr:            envOr("BRIDGE_ADDR", ":8090"),
		UpstreamBaseURL: strings.TrimRight(envOr("UPSTREAM_BASE_URL", "https://ai.onlyarag.com/v1"), "/"),
		APIKey:          strings.TrimSpace(os.Getenv("EDITION_LITELLM_API_KEY")),
		EmbedModel:      strings.TrimSpace(os.Getenv("EMBED_MODEL_OVERRIDE")),
		DeciderModel:    strings.TrimSpace(os.Getenv("DECIDER_MODEL_OVERRIDE")),
		LLMModel:        strings.TrimSpace(os.Getenv("LLM_MODEL_OVERRIDE")),
		HTTPTimeout:     5 * time.Minute,
	}
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

type bridge struct {
	cfg    config
	client *http.Client
}

func newBridge(cfg config) *bridge {
	timeout := cfg.HTTPTimeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	return &bridge{
		cfg:    cfg,
		client: &http.Client{Timeout: timeout},
	}
}

func (b *bridge) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", b.handleHealth)
	mux.HandleFunc("POST /v1/embeddings", b.handleEmbeddings)
	mux.HandleFunc("POST /v1/responses", b.handleResponses)
	mux.HandleFunc("POST /v1/systemone", b.handleSystemOne)
	return mux
}

func (b *bridge) upstreamAuthHeader(r *http.Request) string {
	if b.cfg.APIKey != "" {
		return "Bearer " + b.cfg.APIKey
	}
	return strings.TrimSpace(r.Header.Get("Authorization"))
}

func (b *bridge) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"upstream":       b.cfg.UpstreamBaseURL,
		"key_configured": b.cfg.APIKey != "",
	})
}

func (b *bridge) handleEmbeddings(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}
	if b.cfg.EmbedModel != "" {
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		payload["model"] = b.cfg.EmbedModel
		raw, err = json.Marshal(payload)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "encode failed")
			return
		}
	}

	status, respBody, err := b.postUpstream(r.Context(), "/embeddings", b.upstreamAuthHeader(r), raw, "")
	if err != nil {
		slog.Error("upstream embeddings error", "error", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(respBody)
}

type responsesReq struct {
	Model        string `json:"model"`
	Instructions string `json:"instructions"`
	Input        string `json:"input"`
}

func (b *bridge) handleResponses(w http.ResponseWriter, r *http.Request) {
	var req responsesReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	model := req.Model
	if b.cfg.LLMModel != "" {
		model = b.cfg.LLMModel
	}
	if model == "" {
		writeError(w, http.StatusBadRequest, "model is required")
		return
	}

	messages := make([]chatMessage, 0, 2)
	if strings.TrimSpace(req.Instructions) != "" {
		messages = append(messages, chatMessage{Role: "system", Content: req.Instructions})
	}
	messages = append(messages, chatMessage{Role: "user", Content: req.Input})

	temp := 0.2
	content, status, err := b.chatJSON(r.Context(), b.upstreamAuthHeader(r), chatRequest{
		Model:          model,
		Messages:       messages,
		Temperature:    &temp,
		ResponseFormat: &responseFormat{Type: "json_object"},
	}, "")
	if err != nil {
		slog.Error("upstream responses error", "model", model, "status", status, "error", err)
		if status >= 400 && status < 600 {
			writeError(w, status, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	cleaned := cleanModelJSON(content)
	writeJSON(w, http.StatusOK, map[string]any{
		"output": []map[string]any{
			{
				"type": "message",
				"content": []map[string]any{
					{
						"type": "output_text",
						"text": cleaned,
					},
				},
			},
		},
	})
}

type systemOneReq struct {
	Model     string `json:"model"`
	State     string `json:"state"`
	Questions map[string]struct {
		Type         string `json:"type"`
		Instructions string `json:"instructions"`
	} `json:"questions"`
	Fields map[string]struct {
		Type        string `json:"type"`
		Description string `json:"description"`
	} `json:"fields"`
}

func (b *bridge) handleSystemOne(w http.ResponseWriter, r *http.Request) {
	var req systemOneReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	model := req.Model
	if b.cfg.DeciderModel != "" {
		model = b.cfg.DeciderModel
	}
	if model == "" {
		writeError(w, http.StatusBadRequest, "model is required")
		return
	}

	useFields := len(req.Fields) > 0 && len(req.Questions) == 0
	prompts := make(map[string]string)
	if useFields {
		for k, f := range req.Fields {
			prompts[k] = f.Description
		}
	} else {
		for k, q := range req.Questions {
			prompts[k] = q.Instructions
		}
	}
	if len(prompts) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"answers": map[string]any{}})
		return
	}

	keys := make([]string, 0, len(prompts))
	for k := range prompts {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var userPrompt strings.Builder
	userPrompt.WriteString("STATE:\n")
	userPrompt.WriteString(req.State)
	userPrompt.WriteString("\n\nQUESTIONS (score every exact key from 0.0 to 1.0):\n")
	for _, k := range keys {
		fmt.Fprintf(&userPrompt, "- %q: %s\n", k, prompts[k])
	}

	sysPrompt := `You are a calibrated boolean classifier.
Given a STATE and one or more named QUESTIONS, estimate the probability in [0.0, 1.0] that each question is true for the STATE.
- 0.0 means clearly false or unrelated.
- 0.5 means genuinely uncertain.
- 1.0 means clearly true / directly about the same event or topic.
Return ONLY a single JSON object mapping every exact question key to a numeric probability between 0.0 and 1.0. No markdown, no extra keys, no prose.`

	temp := 0.0
	format := &responseFormat{Type: "json_object"}
	cacheControl := ""
	if model == "qwen-3.8-27b" {
		properties := make(map[string]map[string]string, len(keys))
		for _, key := range keys {
			properties[key] = map[string]string{"type": "number"}
		}
		format = &responseFormat{
			Type: "json_schema",
			JSONSchema: &responseJSONSchema{
				Name:   "systemone_scores",
				Strict: true,
				Schema: map[string]any{
					"type":                 "object",
					"properties":           properties,
					"required":             keys,
					"additionalProperties": false,
				},
			},
		}
		// A retry must be able to generate a fresh reply after incomplete JSON.
		cacheControl = "no-cache, no-store"
	}
	content, status, err := b.chatJSON(r.Context(), b.upstreamAuthHeader(r), chatRequest{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: userPrompt.String()},
		},
		Temperature:    &temp,
		ResponseFormat: format,
	}, cacheControl)
	if err != nil {
		slog.Error("upstream systemone error", "model", model, "status", status, "error", err)
		if status >= 400 && status < 600 {
			writeError(w, status, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	cleaned := cleanModelJSON(content)
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal([]byte(cleaned), &rawMap); err != nil {
		slog.Error("systemone json decode failed", "model", model, "error", err)
		writeError(w, http.StatusBadGateway, "upstream returned non-JSON for systemone")
		return
	}
	// Some models wrap answers inside {"answers": {...}}.
	if nested, ok := rawMap["answers"]; ok && len(rawMap) == 1 {
		var inner map[string]json.RawMessage
		if err := json.Unmarshal(nested, &inner); err == nil {
			rawMap = inner
		}
	}

	answers := make(map[string]any, len(keys))
	for _, k := range keys {
		prob := 0.0
		if rawVal, ok := rawMap[k]; ok {
			prob = parseProbability(rawVal)
		}
		if useFields {
			answers[k] = map[string]any{
				"value":      prob >= 0.5,
				"confidence": prob,
			}
		} else {
			answers[k] = map[string]any{
				"noul": prob,
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"answers": answers})
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type       string              `json:"type"`
	JSONSchema *responseJSONSchema `json:"json_schema,omitempty"`
}

type responseJSONSchema struct {
	Name   string         `json:"name"`
	Strict bool           `json:"strict"`
	Schema map[string]any `json:"schema"`
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Temperature    *float64        `json:"temperature,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func (b *bridge) chatJSON(ctx context.Context, authHeader string, req chatRequest, cacheControl string) (string, int, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return "", 0, err
	}
	status, respBody, err := b.postUpstream(ctx, "/chat/completions", authHeader, body, cacheControl)
	if err != nil {
		return "", 0, err
	}
	if status < 200 || status >= 300 {
		snippet := strings.TrimSpace(string(respBody))
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return "", status, fmt.Errorf("upstream HTTP %d: %s", status, snippet)
	}
	var parsed chatResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", http.StatusBadGateway, fmt.Errorf("decode chat completion: %w", err)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", http.StatusBadGateway, errors.New("upstream returned empty message content")
	}
	return parsed.Choices[0].Message.Content, status, nil
}

func (b *bridge) postUpstream(ctx context.Context, path, authHeader string, body []byte, cacheControl string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.cfg.UpstreamBaseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	if cacheControl != "" {
		req.Header.Set("Cache-Control", cacheControl)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, respBody, nil
}

func cleanModelJSON(s string) string {
	s = strings.TrimSpace(s)
	// Strip <think>...</think> reasoning blocks emitted by thinking models.
	for {
		start := strings.Index(s, "<think>")
		if start < 0 {
			break
		}
		end := strings.Index(s[start:], "</think>")
		if end < 0 {
			s = strings.TrimSpace(s[:start])
			break
		}
		s = strings.TrimSpace(s[:start] + s[start+end+len("</think>"):])
	}
	if strings.HasPrefix(s, "```") && strings.HasSuffix(s, "```") && len(s) > 6 {
		inner := s[3 : len(s)-3]
		if nl := strings.IndexByte(inner, '\n'); nl >= 0 {
			lang := strings.TrimSpace(inner[:nl])
			if lang == "" || strings.EqualFold(lang, "json") {
				inner = inner[nl+1:]
			}
		}
		s = strings.TrimSpace(inner)
	}
	// If model added prose around a JSON object, extract outermost {...}.
	if !json.Valid([]byte(s)) {
		first := strings.IndexByte(s, '{')
		last := strings.LastIndexByte(s, '}')
		if first >= 0 && last > first {
			candidate := strings.TrimSpace(s[first : last+1])
			if json.Valid([]byte(candidate)) {
				return candidate
			}
		}
	}
	return s
}

func parseProbability(raw json.RawMessage) float64 {
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return clampProb(f)
	}
	var bv bool
	if err := json.Unmarshal(raw, &bv); err == nil {
		if bv {
			return 0.95
		}
		return 0.05
	}
	var sv string
	if err := json.Unmarshal(raw, &sv); err == nil {
		sv = strings.TrimSpace(strings.ToLower(sv))
		if sv == "true" || sv == "yes" {
			return 0.95
		}
		if sv == "false" || sv == "no" {
			return 0.05
		}
		if parsed, err := strconv.ParseFloat(sv, 64); err == nil {
			return clampProb(parsed)
		}
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		for _, k := range []string{"noul", "probability", "prob", "score", "confidence"} {
			if v, ok := obj[k]; ok {
				return parseProbability(v)
			}
		}
		if v, ok := obj["value"]; ok {
			return parseProbability(v)
		}
	}
	return 0.0
}

func clampProb(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		if v <= 100 {
			return v / 100.0
		}
		return 1
	}
	return v
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{"message": msg},
	})
}

func main() {
	cfg := loadConfig()
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           newBridge(cfg).routes(),
		ReadHeaderTimeout: 15 * time.Second,
	}
	slog.Info("edition-ai-bridge listening", "addr", cfg.Addr, "upstream", cfg.UpstreamBaseURL, "key_configured", cfg.APIKey != "")
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server exited", "error", err)
		os.Exit(1)
	}
}
