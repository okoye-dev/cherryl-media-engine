package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/okoye-dev/cherryl-media-engine/internal/models"
	"github.com/okoye-dev/cherryl-media-engine/internal/services"
	"github.com/okoye-dev/cherryl-media-engine/internal/store"
)

func TestMarkPosted(t *testing.T) {
	mem := store.NewMemoryStore()
	for _, a := range []models.Article{
		{ID: "live-id", Slug: "live", Title: "Live", Status: models.StatusPublished, PublishedAt: time.Now().Add(-time.Hour)},
		{ID: "draft-id", Slug: "draft", Title: "Draft", Status: models.StatusDraft},
	} {
		if err := mem.Save(t.Context(), &a); err != nil {
			t.Fatal(err)
		}
	}
	h := NewPublicationHandler(services.NewArticleService(mem, nil), mem)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/publications", h.Status)
	mux.HandleFunc("GET /api/articles/{id}/publications", h.List)
	mux.HandleFunc("PUT /api/articles/{id}/publications/{channel}", h.Mark)
	mux.HandleFunc("DELETE /api/articles/{id}/publications/{channel}", h.Unmark)

	call := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"PUT", "/api/articles/live/publications/x", `{"text":"Hello"}`, 200},
		{"PUT", "/api/articles/live/publications/myspace", `{"text":"Hello"}`, 400},
		{"PUT", "/api/articles/live/publications/x", `{"text":" "}`, 400},
		{"PUT", "/api/articles/draft/publications/x", `{"text":"Hello"}`, 409},
		{"PUT", "/api/articles/nothing/publications/x", `{"text":"Hello"}`, 404},
	} {
		if got, body := call(c.method, c.path, c.body); got != c.want {
			t.Errorf("%s %s %s: got %d want %d (%s)", c.method, c.path, c.body, got, c.want, body)
		}
	}
	if _, body := call("GET", "/api/articles/live/publications", ""); !strings.Contains(body, `"channel":"x"`) {
		t.Errorf("list after mark: %s", body)
	}
	if _, body := call("GET", "/api/publications?ids=live-id,draft-id", ""); !strings.Contains(body, `"live-id":["x"]`) {
		t.Errorf("status after mark: %s", body)
	}
	call("DELETE", "/api/articles/live/publications/x", "")
	if _, body := call("GET", "/api/articles/live/publications", ""); strings.Contains(body, `"channel"`) {
		t.Errorf("list after unmark: %s", body)
	}
}
