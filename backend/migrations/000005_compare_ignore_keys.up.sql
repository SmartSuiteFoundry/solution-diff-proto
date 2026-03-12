ALTER TABLE version_compare_runs
    ADD COLUMN IF NOT EXISTS ignore_property_keys_json JSONB NOT NULL DEFAULT '[]'::jsonb;

