package store

import (
	"context"
	"sort"
	"time"

	"github.com/okoye-dev/cherryl-media-engine/internal/models"
)

type PublicationStore interface {
	ListPublications(ctx context.Context, articleID string) ([]models.ChannelPublication, error)
	// PostedChannels maps each story id that was posted somewhere to its channels.
	PostedChannels(ctx context.Context, articleIDs []string) (map[string][]string, error)
	// MarkPublished keeps the first date if the channel was already marked.
	MarkPublished(ctx context.Context, articleID, channel, text string) (models.ChannelPublication, error)
	UnmarkPublished(ctx context.Context, articleID, channel string) error
}

func (s *PGStore) ListPublications(ctx context.Context, articleID string) ([]models.ChannelPublication, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT channel, payload, COALESCE(published_at, created_at)
		FROM channel_publications
		WHERE article_id = $1 AND status = 'published'
		ORDER BY channel`, articleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []models.ChannelPublication{}
	for rows.Next() {
		var p models.ChannelPublication
		if err := rows.Scan(&p.Channel, &p.Text, &p.PublishedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PGStore) MarkPublished(ctx context.Context, articleID, channel, text string) (models.ChannelPublication, error) {
	p := models.ChannelPublication{Channel: channel}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO channel_publications (article_id, channel, status, payload, published_at)
		VALUES ($1, $2, 'published', $3, NOW())
		ON CONFLICT (article_id, channel) DO UPDATE SET
			status = 'published',
			payload = EXCLUDED.payload,
			published_at = COALESCE(channel_publications.published_at, EXCLUDED.published_at)
		RETURNING payload, published_at`, articleID, channel, text).Scan(&p.Text, &p.PublishedAt)
	return p, err
}

func (s *PGStore) UnmarkPublished(ctx context.Context, articleID, channel string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM channel_publications WHERE article_id = $1 AND channel = $2`, articleID, channel)
	return err
}

func (m *MemoryStore) ListPublications(_ context.Context, articleID string) ([]models.ChannelPublication, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []models.ChannelPublication{}
	for _, p := range m.publications[articleID] {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Channel < out[j].Channel })
	return out, nil
}

func (m *MemoryStore) MarkPublished(_ context.Context, articleID, channel, text string) (models.ChannelPublication, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.publications[articleID] == nil {
		m.publications[articleID] = map[string]models.ChannelPublication{}
	}
	p, ok := m.publications[articleID][channel]
	if !ok {
		p = models.ChannelPublication{Channel: channel, PublishedAt: time.Now().UTC()}
	}
	p.Text = text
	m.publications[articleID][channel] = p
	return p, nil
}

func (m *MemoryStore) UnmarkPublished(_ context.Context, articleID, channel string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.publications[articleID], channel)
	return nil
}

func (s *PGStore) PostedChannels(ctx context.Context, articleIDs []string) (map[string][]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT article_id::text, channel FROM channel_publications
		WHERE article_id::text = ANY($1) AND status = 'published'`, articleIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]string{}
	for rows.Next() {
		var id, channel string
		if err := rows.Scan(&id, &channel); err != nil {
			return nil, err
		}
		out[id] = append(out[id], channel)
	}
	return out, rows.Err()
}

func (m *MemoryStore) PostedChannels(_ context.Context, articleIDs []string) (map[string][]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string][]string{}
	for _, id := range articleIDs {
		for channel := range m.publications[id] {
			out[id] = append(out[id], channel)
		}
	}
	return out, nil
}
