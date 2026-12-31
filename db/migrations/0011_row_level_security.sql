-- Supabase exposes tables in the public schema through its own REST API. With row level security
-- on and no policies, that API can read and write nothing. The Go backend connects as the table
-- owner, which row level security does not restrict.
ALTER TABLE articles ENABLE ROW LEVEL SECURITY;
ALTER TABLE uploads ENABLE ROW LEVEL SECURITY;
ALTER TABLE sources ENABLE ROW LEVEL SECURITY;
ALTER TABLE ingested_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE suggested_stories ENABLE ROW LEVEL SECURITY;
ALTER TABLE channel_publications ENABLE ROW LEVEL SECURITY;
ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE site_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE curated_sections ENABLE ROW LEVEL SECURITY;
ALTER TABLE post_subscribers ENABLE ROW LEVEL SECURITY;
ALTER TABLE post_email_dispatches ENABLE ROW LEVEL SECURITY;
ALTER TABLE schema_migrations ENABLE ROW LEVEL SECURITY;
