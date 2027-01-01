CREATE TABLE technologies (
    id uuid PRIMARY KEY,
    slug slug NOT NULL UNIQUE,
    name text NOT NULL,
    icon_key text,
    usage_context text NOT NULL
        CHECK (usage_context IN ('professional', 'portfolio', 'learning')),
    display_order integer NOT NULL DEFAULT 0,
    is_visible boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT technologies_name_present CHECK (length(trim(name)) > 0)
);

CREATE TRIGGER technologies_set_updated_at
    BEFORE UPDATE ON technologies
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX technologies_visible_idx
    ON technologies (usage_context, display_order)
    WHERE is_visible;

CREATE TABLE project_categories (
    id uuid PRIMARY KEY,
    slug slug NOT NULL UNIQUE,
    display_order integer NOT NULL DEFAULT 0,
    is_visible boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER project_categories_set_updated_at
    BEFORE UPDATE ON project_categories
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE project_category_translations (
    category_id uuid NOT NULL REFERENCES project_categories (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    name text NOT NULL,
    description text,
    PRIMARY KEY (category_id, locale),
    CONSTRAINT project_category_translations_name_present CHECK (length(trim(name)) > 0)
);

CREATE TABLE projects (
    id uuid PRIMARY KEY,
    category_id uuid REFERENCES project_categories (id) ON DELETE SET NULL,
    is_featured boolean NOT NULL DEFAULT false,
    display_order integer NOT NULL DEFAULT 0,
    repository_url text,
    live_demo_url text,
    started_on date,
    ended_on date,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT projects_date_order CHECK (ended_on IS NULL OR started_on IS NULL OR ended_on >= started_on)
);

CREATE TRIGGER projects_set_updated_at
    BEFORE UPDATE ON projects
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX projects_featured_idx ON projects (is_featured, display_order) WHERE is_featured;

CREATE TABLE project_translations (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    slug slug NOT NULL,
    title text NOT NULL,
    summary text NOT NULL DEFAULT '',
    seo_title text,
    seo_description text,
    status text NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'published', 'archived')),
    published_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, locale),
    UNIQUE (locale, slug),
    CONSTRAINT project_translations_title_present CHECK (length(trim(title)) > 0),
    CONSTRAINT project_translations_published_has_timestamp
        CHECK (status <> 'published' OR published_at IS NOT NULL)
);

CREATE TRIGGER project_translations_set_updated_at
    BEFORE UPDATE ON project_translations
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX project_translations_public_idx
    ON project_translations (locale, published_at DESC)
    WHERE status = 'published';

CREATE TABLE project_case_study_sections (
    id uuid PRIMARY KEY,
    translation_id uuid NOT NULL REFERENCES project_translations (id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN (
        'overview', 'problem', 'context', 'architecture', 'domain_design',
        'decisions', 'challenges', 'implementation', 'results'
    )),
    display_order integer NOT NULL DEFAULT 0,
    body text NOT NULL,
    UNIQUE (translation_id, kind),
    CONSTRAINT project_case_study_sections_body_present CHECK (length(trim(body)) > 0)
);

CREATE INDEX project_case_study_sections_order_idx
    ON project_case_study_sections (translation_id, display_order);

CREATE TABLE project_technologies (
    project_id uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    technology_id uuid NOT NULL REFERENCES technologies (id) ON DELETE CASCADE,
    display_order integer NOT NULL DEFAULT 0,
    PRIMARY KEY (project_id, technology_id)
);

CREATE INDEX project_technologies_by_technology_idx ON project_technologies (technology_id);

CREATE TABLE project_related_projects (
    project_id uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    related_project_id uuid NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    display_order integer NOT NULL DEFAULT 0,
    PRIMARY KEY (project_id, related_project_id),
    CONSTRAINT project_related_projects_not_self CHECK (project_id <> related_project_id)
);

CREATE TABLE experiences (
    id uuid PRIMARY KEY,
    company_name text NOT NULL,
    company_url text,
    location text NOT NULL DEFAULT '',
    started_on date NOT NULL,
    ended_on date,
    display_order integer NOT NULL DEFAULT 0,
    is_visible boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT experiences_company_present CHECK (length(trim(company_name)) > 0),
    CONSTRAINT experiences_date_order CHECK (ended_on IS NULL OR ended_on >= started_on)
);

CREATE TRIGGER experiences_set_updated_at
    BEFORE UPDATE ON experiences
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX experiences_timeline_idx
    ON experiences (started_on DESC, display_order)
    WHERE is_visible;

CREATE TABLE experience_translations (
    experience_id uuid NOT NULL REFERENCES experiences (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    job_title text NOT NULL,
    company_description text NOT NULL DEFAULT '',
    summary text NOT NULL DEFAULT '',
    PRIMARY KEY (experience_id, locale),
    CONSTRAINT experience_translations_title_present CHECK (length(trim(job_title)) > 0)
);

CREATE TABLE experience_highlights (
    id uuid PRIMARY KEY,
    experience_id uuid NOT NULL REFERENCES experiences (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    kind text NOT NULL CHECK (kind IN ('responsibility', 'achievement')),
    body text NOT NULL,
    display_order integer NOT NULL DEFAULT 0,
    CONSTRAINT experience_highlights_body_present CHECK (length(trim(body)) > 0)
);

CREATE INDEX experience_highlights_lookup_idx
    ON experience_highlights (experience_id, locale, kind, display_order);

CREATE TABLE experience_technologies (
    experience_id uuid NOT NULL REFERENCES experiences (id) ON DELETE CASCADE,
    technology_id uuid NOT NULL REFERENCES technologies (id) ON DELETE CASCADE,
    display_order integer NOT NULL DEFAULT 0,
    PRIMARY KEY (experience_id, technology_id)
);

CREATE TABLE skill_categories (
    id uuid PRIMARY KEY,
    slug slug NOT NULL UNIQUE,
    display_order integer NOT NULL DEFAULT 0,
    is_visible boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER skill_categories_set_updated_at
    BEFORE UPDATE ON skill_categories
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE skill_category_translations (
    category_id uuid NOT NULL REFERENCES skill_categories (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    name text NOT NULL,
    PRIMARY KEY (category_id, locale),
    CONSTRAINT skill_category_translations_name_present CHECK (length(trim(name)) > 0)
);

CREATE TABLE skills (
    id uuid PRIMARY KEY,
    category_id uuid NOT NULL REFERENCES skill_categories (id) ON DELETE CASCADE,
    technology_id uuid REFERENCES technologies (id) ON DELETE SET NULL,
    proficiency_label text
        CHECK (proficiency_label IS NULL OR proficiency_label IN ('professional', 'working', 'exploring')),
    display_order integer NOT NULL DEFAULT 0,
    is_visible boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER skills_set_updated_at
    BEFORE UPDATE ON skills
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX skills_by_category_idx ON skills (category_id, display_order) WHERE is_visible;

CREATE TABLE skill_translations (
    skill_id uuid NOT NULL REFERENCES skills (id) ON DELETE CASCADE,
    locale locale_code NOT NULL,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    PRIMARY KEY (skill_id, locale),
    CONSTRAINT skill_translations_name_present CHECK (length(trim(name)) > 0)
);
