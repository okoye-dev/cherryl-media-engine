package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/okoye-dev/cherryl-media-engine/internal/httputil"
	"github.com/okoye-dev/cherryl-media-engine/internal/models"
	"github.com/okoye-dev/cherryl-media-engine/internal/services"
	"github.com/okoye-dev/cherryl-media-engine/internal/store"
)

// handPosted lists the channels that a person posts to by hand.
var handPosted = map[string]bool{"x": true, "linkedin": true}

type PublicationHandler struct {
	articles services.ArticleService
	store    store.PublicationStore
}

func NewPublicationHandler(a services.ArticleService, s store.PublicationStore) *PublicationHandler {
	return &PublicationHandler{articles: a, store: s}
}

// article finds the story named in the path, by address or id. It writes the error itself.
func (h *PublicationHandler) article(w http.ResponseWriter, r *http.Request) *models.Article {
	art, err := h.articles.GetArticle(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		httputil.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Story not found")
		return nil
	}
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "FETCH_FAILED", err.Error())
		return nil
	}
	return art
}

func (h *PublicationHandler) channel(w http.ResponseWriter, r *http.Request) (string, bool) {
	c := r.PathValue("channel")
	if !handPosted[c] {
		httputil.WriteError(w, http.StatusBadRequest, "UNKNOWN_CHANNEL", "Channel must be x or linkedin")
		return "", false
	}
	return c, true
}

func (h *PublicationHandler) List(w http.ResponseWriter, r *http.Request) {
	art := h.article(w, r)
	if art == nil {
		return
	}
	list, err := h.store.ListPublications(r.Context(), art.ID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "FETCH_FAILED", err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, list)
}

func (h *PublicationHandler) Mark(w http.ResponseWriter, r *http.Request) {
	channel, ok := h.channel(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Text) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "The post text is required")
		return
	}
	art := h.article(w, r)
	if art == nil {
		return
	}
	if !visibleToPublic(art) {
		httputil.WriteError(w, http.StatusConflict, "NOT_LIVE", "Publish the story before you mark it as posted")
		return
	}
	p, err := h.store.MarkPublished(r.Context(), art.ID, channel, body.Text)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, p)
}

func (h *PublicationHandler) Unmark(w http.ResponseWriter, r *http.Request) {
	channel, ok := h.channel(w, r)
	if !ok {
		return
	}
	art := h.article(w, r)
	if art == nil {
		return
	}
	if err := h.store.UnmarkPublished(r.Context(), art.ID, channel); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// Status tells the story list which of the given stories (?ids=a,b) were posted, and where.
func (h *PublicationHandler) Status(w http.ResponseWriter, r *http.Request) {
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	if len(ids) > 100 {
		httputil.WriteError(w, http.StatusBadRequest, "TOO_MANY", "Ask for 100 stories or fewer")
		return
	}
	posted, err := h.store.PostedChannels(r.Context(), ids)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "FETCH_FAILED", err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, posted)
}
