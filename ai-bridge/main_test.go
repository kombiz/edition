package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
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
		assertBridgeCacheControl(t, r, "")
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
		assertBridgeCacheControl(t, r, "")
		var req struct {
			ResponseFormat json.RawMessage `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode upstream request: %v", err)
		}
		assertBridgeJSON(t, req.ResponseFormat, `{"type":"json_object"}`)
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

func TestBridgeSystemOneQwenSchemaAndCacheControl(t *testing.T) {
	const qwen = "qwen-3.8-27b"
	const flash = "halogen-qwen3.8-flash-next"
	tests := []struct {
		name, model, override, input, wantAnswers string
	}{
		{
			name: "questions with exact keys", model: qwen, input: "questions",
			wantAnswers: `{"answers":{"z-2":{"noul":0.88},"a.1":{"noul":0.12}}}`,
		},
		{
			name: "override to Qwen with fields", model: "clairic-flash", override: qwen, input: "fields",
			wantAnswers: `{"answers":{"z-2":{"value":true,"confidence":0.88},"a.1":{"value":false,"confidence":0.12}}}`,
		},
		{
			name: "override away from Qwen", model: qwen, override: flash, input: "questions",
			wantAnswers: `{"answers":{"z-2":{"noul":0.88},"a.1":{"noul":0.12}}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			effectiveModel := tt.model
			if tt.override != "" {
				effectiveModel = tt.override
			}
			cacheControl := ""
			wantFormat := `{"type":"json_object"}`
			if effectiveModel == qwen {
				cacheControl = "no-cache, no-store"
				wantFormat = `{
					"type": "json_schema",
					"json_schema": {
						"name": "systemone_scores",
						"strict": true,
						"schema": {
							"type": "object",
							"properties": {"a.1": {"type": "number"}, "z-2": {"type": "number"}},
							"required": ["a.1", "z-2"],
							"additionalProperties": false
						}
					}
				}`
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/chat/completions" {
					t.Errorf("path = %q, want /chat/completions", r.URL.Path)
				}
				assertBridgeCacheControl(t, r, cacheControl)
				var req struct {
					Model          string          `json:"model"`
					ResponseFormat json.RawMessage `json:"response_format"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Errorf("decode upstream request: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if req.Model != effectiveModel {
					t.Errorf("model = %q, want %q", req.Model, effectiveModel)
				}
				assertBridgeJSON(t, req.ResponseFormat, wantFormat)
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"z-2\":0.88,\"a.1\":0.12}"}}]}`))
			}))
			defer upstream.Close()

			b := newBridge(config{UpstreamBaseURL: upstream.URL, DeciderModel: tt.override})
			rec := httptest.NewRecorder()
			body := `{"model":"` + tt.model + `","state":"Story","` + tt.input + `":{"z-2":{},"a.1":{}}}`
			b.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/systemone", strings.NewReader(body)))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			assertBridgeJSON(t, rec.Body.Bytes(), tt.wantAnswers)
		})
	}
}

func assertBridgeCacheControl(t *testing.T, req *http.Request, want string) {
	t.Helper()
	if got := req.Header.Get("Cache-Control"); got != want {
		t.Errorf("Cache-Control = %q, want %q", got, want)
	}
}

func assertBridgeJSON(t *testing.T, actual []byte, expected string) {
	t.Helper()
	var got, want any
	if err := json.Unmarshal(actual, &got); err != nil {
		t.Errorf("invalid actual JSON: %v", err)
		return
	}
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Errorf("invalid expected JSON: %v", err)
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("JSON = %s, want %s", actual, expected)
	}
}
