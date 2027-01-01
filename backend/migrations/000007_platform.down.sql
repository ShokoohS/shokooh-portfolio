DROP INDEX IF EXISTS blog_post_translations_search_trigram_idx;
DROP INDEX IF EXISTS blog_post_translations_search_vector_idx;
ALTER TABLE blog_post_translations
    DROP COLUMN IF EXISTS search_vector,
    DROP COLUMN IF EXISTS search_text;

DROP INDEX IF EXISTS project_translations_search_trigram_idx;
DROP INDEX IF EXISTS project_translations_search_vector_idx;
ALTER TABLE project_translations
    DROP COLUMN IF EXISTS search_vector,
    DROP COLUMN IF EXISTS search_text;

DROP TABLE IF EXISTS analytics_daily;
DROP TABLE IF EXISTS page_views;
DROP TABLE IF EXISTS site_settings;
DROP TABLE IF EXISTS contact_messages;
