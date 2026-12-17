-- Existing routes share traffic equally within their priority tier.
ALTER TABLE model_bindings
    ADD COLUMN IF NOT EXISTS weight INTEGER NOT NULL DEFAULT 100
    CHECK (weight BETWEEN 1 AND 10000);
