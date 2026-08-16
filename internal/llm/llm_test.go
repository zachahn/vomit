package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func collect(t *testing.T, c *Client) string {
	t.Helper()
	var got strings.Builder
	if err := c.Chat(context.Background(), "sys", "user", func(s string) {
		got.WriteString(s)
	}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	return got.String()
}

func TestStreamReadsDeltas(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != chatPath {
			t.Errorf("path = %q", r.URL.Path)
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"reasoning\":\"hmm\"}}]}\n\n")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"one \"}}]}\n\n")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"two\"}}]}\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Model: "m"}
	if got := collect(t, c); got != "one two" {
		t.Errorf("Chat wrote %q, want the reasoning left out", got)
	}
}

func TestStreamErrorNamesTheModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "data: {\"error\":{\"message\":\"model not found\"}}\n\n")
	}))
	defer srv.Close()

	err := (&Client{BaseURL: srv.URL, Model: "absent"}).Chat(context.Background(), "s", "u", nil)
	if err == nil || !strings.Contains(err.Error(), "absent") {
		t.Errorf("error = %v, want it to name the model", err)
	}
}

func TestAuthHeaderGetsBearerPrefix(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("Authorization")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	collect(t, &Client{BaseURL: srv.URL, Model: "m", Token: "sk-abc"})
	if seen != "Bearer sk-abc" {
		t.Errorf("Authorization = %q", seen)
	}
}

func TestAuthTokenWithSchemeIsLeftAlone(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("X-Api-Key")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	collect(t, &Client{BaseURL: srv.URL, Model: "m", Header: "X-Api-Key", Token: "raw-token"})
	if seen != "raw-token" {
		t.Errorf("X-Api-Key = %q, want the token unchanged", seen)
	}
}

func TestCredentialErrorSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"bad key"}`)
	}))
	defer srv.Close()

	err := (&Client{BaseURL: srv.URL, Model: "m"}).Chat(context.Background(), "s", "u", nil)
	if err == nil || !strings.Contains(err.Error(), "credentials") {
		t.Errorf("error = %v, want it to name the credentials", err)
	}
}

func TestModelsListsTheServersModels(t *testing.T) {
	var method string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != modelsPath {
			t.Errorf("path = %q", r.URL.Path)
		}
		method = r.Method
		if got := r.Header.Get("Authorization"); got != "Bearer sk-abc" {
			t.Errorf("Authorization = %q", got)
		}
		io.WriteString(w, `{"object":"list","data":[
			{"id":"qwen3.5:9b-mlx"},{"id":"gpt-oss:20b"},{"id":""}]}`)
	}))
	defer srv.Close()

	names, err := (&Client{BaseURL: srv.URL, Token: "sk-abc"}).Models(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if method != http.MethodGet {
		t.Errorf("method = %q", method)
	}
	if len(names) != 2 || names[0] != "gpt-oss:20b" || names[1] != "qwen3.5:9b-mlx" {
		t.Errorf("names = %v, want the two ids sorted", names)
	}
}

func TestModelsReportsAServerThatHasNoList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, "no such route")
	}))
	defer srv.Close()

	_, err := (&Client{BaseURL: srv.URL}).Models(context.Background())
	if err == nil || !strings.Contains(err.Error(), modelsPath) {
		t.Errorf("error = %v, want it to name %s", err, modelsPath)
	}
}

func TestUnreachableEndpointNamesTheURL(t *testing.T) {
	c := &Client{BaseURL: "http://127.0.0.1:1", Model: "m"}
	err := c.Chat(context.Background(), "s", "u", nil)
	if err == nil || !strings.Contains(err.Error(), "127.0.0.1:1") {
		t.Errorf("error = %v, want it to name the url", err)
	}
}
