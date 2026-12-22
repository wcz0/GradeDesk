package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchAvailableModelsDedupesAndSorts(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"qwen3.8-flash"},{"id":"gemini-3.5-flash"},{"id":"qwen3.8-flash"},{"id":" "}]}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient()
	models, err := c.FetchAvailableModels(context.Background(), srv.URL+"/v1/", "sk-demo", false)
	if err != nil {
		t.Fatalf("FetchAvailableModels failed: %v", err)
	}
	if gotAuth != "Bearer sk-demo" {
		t.Fatalf("unexpected auth header: %q", gotAuth)
	}
	if len(models) != 2 || models[0] != "gemini-3.5-flash" || models[1] != "qwen3.8-flash" {
		t.Fatalf("unexpected models: %v", models)
	}
	if _, err := c.FetchAvailableModels(context.Background(), srv.URL+"/v1", "", false); err == nil {
		t.Fatal("expected error when API key missing and allowEmptyKey=false")
	}
}
