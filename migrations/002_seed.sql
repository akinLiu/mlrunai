-- Seed settings and a starter model catalog (editable in admin).
-- Note: seeded model/version names are starter templates. Exact upstream model IDs are entered
-- per supplier binding in the admin console once supplier credentials and docs are available.

INSERT INTO settings (key, value) VALUES
    ('registration_enabled', 'true'::jsonb),
    ('max_upload_mb', '50'::jsonb),
    ('default_storage_quota_mb', '10240'::jsonb),
    ('max_concurrent_tasks_per_user', '4'::jsonb),
    ('max_concurrent_tasks_per_api_key', '2'::jsonb),
    ('asset_retention_days', '15'::jsonb),
    ('platform_name', '"MLRun AI"'::jsonb),
    ('announcement', '""'::jsonb)
ON CONFLICT (key) DO NOTHING;

-- Starter model catalog -----------------------------------------------------
WITH m AS (
    INSERT INTO models (slug, name, vendor, modality, description, display_order, status)
    VALUES
        ('google-imagen', 'Google Imagen', 'Google', 'image', 'Google Imagen family for high quality text-to-image generation.', 10, 'active'),
        ('google-gemini-image', 'Google Gemini Image', 'Google', 'image', 'Google Gemini image generation family.', 20, 'active'),
        ('openai-gpt-image', 'OpenAI GPT Image', 'OpenAI', 'image', 'OpenAI GPT Image family for text-to-image generation.', 30, 'active'),
        ('openai-dalle', 'OpenAI DALL-E', 'OpenAI', 'image', 'OpenAI DALL-E family for text-to-image generation.', 40, 'active'),
        ('happywan-video', 'Happywan Video', 'Happywan', 'video', 'Happywan video generation model.', 50, 'active'),
        ('magi-2-video', 'Magi-2 Video', 'Magi-2', 'video', 'Magi-2 video generation model.', 60, 'active')
    ON CONFLICT (slug) DO NOTHING
    RETURNING id, slug
)
INSERT INTO model_versions (model_id, version, label, capabilities, param_schema, base_price_micros, status)
SELECT m.id, v.version, v.label, v.capabilities, v.param_schema, v.base_price_micros, 'active'
FROM m
JOIN (VALUES
    ('google-imagen', 'imagen-4', 'Imagen 4', '{"text_to_image":true,"image_to_image":false}'::jsonb,
     '[{"key":"size","label":"Size","type":"select","required":true,"default":"1024x1024","options":["1024x1024","1024x1792","1792x1024"]},{"key":"count","label":"Image Count","type":"select","required":true,"default":"1","options":["1","2"]}]'::jsonb,
     40000::bigint),
    ('google-gemini-image', 'gemini-image', 'Gemini Image', '{"text_to_image":true,"image_to_image":false}'::jsonb,
     '[{"key":"size","label":"Size","type":"select","required":true,"default":"1024x1024","options":["1024x1024","1024x1792","1792x1024"]},{"key":"count","label":"Image Count","type":"select","required":true,"default":"1","options":["1","2"]}]'::jsonb,
     40000::bigint),
    ('openai-gpt-image', 'gpt-image-1', 'GPT Image 1', '{"text_to_image":true,"image_to_image":false}'::jsonb,
     '[{"key":"size","label":"Size","type":"select","required":true,"default":"1024x1024","options":["1024x1024","1024x1536","1536x1024"]},{"key":"quality","label":"Quality","type":"select","required":true,"default":"standard","options":["standard","high"]},{"key":"count","label":"Image Count","type":"select","required":true,"default":"1","options":["1","2"]}]'::jsonb,
     40000::bigint),
    ('openai-dalle', 'dall-e-3', 'DALL-E 3', '{"text_to_image":true,"image_to_image":false}'::jsonb,
     '[{"key":"size","label":"Size","type":"select","required":true,"default":"1024x1024","options":["1024x1024","1024x1792","1792x1024"]},{"key":"quality","label":"Quality","type":"select","required":true,"default":"standard","options":["standard","hd"]}]'::jsonb,
     40000::bigint),
    ('happywan-video', 'happywan-v1', 'Happywan V1', '{"text_to_video":true,"image_to_video":false}'::jsonb,
     '[{"key":"aspect_ratio","label":"Aspect Ratio","type":"select","required":true,"default":"16:9","options":["16:9","9:16","1:1"]},{"key":"duration","label":"Duration (s)","type":"select","required":true,"default":"5","options":["5","10"]},{"key":"resolution","label":"Resolution","type":"select","required":true,"default":"720p","options":["720p","1080p"]}]'::jsonb,
     500000::bigint),
    ('magi-2-video', 'magi-2', 'Magi-2', '{"text_to_video":true,"image_to_video":false}'::jsonb,
     '[{"key":"aspect_ratio","label":"Aspect Ratio","type":"select","required":true,"default":"16:9","options":["16:9","9:16","1:1"]},{"key":"duration","label":"Duration (s)","type":"select","required":true,"default":"5","options":["5","10"]},{"key":"resolution","label":"Resolution","type":"select","required":true,"default":"720p","options":["720p","1080p"]}]'::jsonb,
     500000::bigint)
) AS v(slug, version, label, capabilities, param_schema, base_price_micros) ON v.slug = m.slug
ON CONFLICT (model_id, version) DO NOTHING;

-- Starter price rules -------------------------------------------------------
INSERT INTO price_rules (model_version_id, param_key, param_value, price_micros)
SELECT mv.id, r.param_key, r.param_value, r.price_micros
FROM model_versions mv
JOIN (VALUES
    ('gpt-image-1', 'quality', 'high', 20000::bigint),
    ('gpt-image-1', 'count', '2', 40000::bigint),
    ('dall-e-3', 'quality', 'hd', 40000::bigint),
    ('imagen-4', 'count', '2', 40000::bigint),
    ('gemini-image', 'count', '2', 40000::bigint),
    ('happywan-v1', 'duration', '10', 500000::bigint),
    ('happywan-v1', 'resolution', '1080p', 200000::bigint),
    ('magi-2', 'duration', '10', 500000::bigint),
    ('magi-2', 'resolution', '1080p', 200000::bigint)
) AS r(version, param_key, param_value, price_micros) ON r.version = mv.version
ON CONFLICT (model_version_id, param_key, param_value) DO NOTHING;
