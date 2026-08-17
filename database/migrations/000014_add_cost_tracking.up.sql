ALTER TABLE generated_images
    ADD COLUMN cost_usd NUMERIC(12, 6);

ALTER TABLE generated_videos
    ADD COLUMN cost_usd NUMERIC(12, 6);
