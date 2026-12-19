package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBridgeEmbeddingsPassthroughAndKeyInjection(t *testing.T) {
	var gotAuth string
	var gotModel string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotModel, _ = req["model"].(string)
		writeJSON(w, http.StatusOK, map[string]any{
			"data": []map[string]any{{"index": 0, "embedding": []float32{0.1, 0.2}}},
		})
	}))
	defer upstream.Close()

	b := newBridge(config{
		UpstreamBaseURL: upstream.URL,
		APIKey:          "sk-test-litellm",
		EmbedModel:      "qwen3-embedding-4b",
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(`{"model":"emb-qwen3","input":["hello"]}`))
	req.Header.Set("Authorization", "Bearer bridge-enabled")
	b.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotAuth != "Bearer sk-test-litellm" {
		t.Fatalf("auth = %q, want configured API key", gotAuth)
	}
	if gotModel != "qwen3-embedding-4b" {
		t.Fatalf("model = %q, want override qwen3-embedding-4b", gotModel)
	}
}

func TestBridgeResponsesStripsThinkAndWrapsOutput(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": "<think>planning JSON</think>\n```json\n{\"headline\":\"Test\",\"overview_md\":\"Summary\"}\n```",
					},
				},
			},
		})
	}))
	defer upstream.Close()

	b := newBridge(config{UpstreamBaseURL: upstream.URL, APIKey: "sk-test"})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewBufferString(`{"model":"qwen-3.8-27b","instructions":"Return JSON","input":"story"}`))
	b.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Output) != 1 || len(out.Output[0].Content) != 1 {
		t.Fatalf("unexpected output shape: %+v", out)
	}
	var inner map[string]string
	if err := json.Unmarshal([]byte(out.Output[0].Content[0].Text), &inner); err != nil {
		t.Fatalf("inner JSON invalid: %v (raw=%q)", err, out.Output[0].Content[0].Text)
	}
	if inner["headline"] != "Test" {
		t.Fatalf("headline = %q, want Test", inner["headline"])
	}
}

func TestBridgeSystemOneQuestionsAndFields(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": "<think>check</think>{\"c1\": 0.88, \"c2\": 0.12}",
					},
				},
			},
		})
	}))
	defer upstream.Close()

	b := newBridge(config{UpstreamBaseURL: upstream.URL, APIKey: "sk-test"})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/systemone", strings.NewReader(`{
		"model":"halogen-qwen3.8-flash-next",
		"state":"Article A",
		"questions":{
			"c1":{"type":"noul","instructions":"Same event as cluster 1?"},
			"c2":{"type":"noul","instructions":"Same event as cluster 2?"},
			"c3":{"type":"noul","instructions":"Missing key defaults to 0"}
		}
	}`))
	b.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Answers map[string]struct {
			NOUL float64 `json:"noul"`
		} `json:"answers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Answers["c1"].NOUL != 0.88 || resp.Answers["c2"].NOUL != 0.12 || resp.Answers["c3"].NOUL != 0.0 {
		t.Fatalf("unexpected answers: %+v", resp.Answers)
	}
}
