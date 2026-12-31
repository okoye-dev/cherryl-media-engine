-- One record for each story and channel, so a hand-made post is recorded one time only.
CREATE UNIQUE INDEX IF NOT EXISTS uq_channel_publications_article_channel
    ON channel_publications(article_id, channel);
