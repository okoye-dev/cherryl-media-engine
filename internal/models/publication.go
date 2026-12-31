package models

import "time"

// ChannelPublication records that a person posted a story on an outside channel.
type ChannelPublication struct {
	Channel     string    `json:"channel"`
	Text        string    `json:"text"`
	PublishedAt time.Time `json:"publishedAt"`
}
