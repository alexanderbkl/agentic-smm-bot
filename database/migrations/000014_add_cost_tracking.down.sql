ALTER TABLE generated_videos
    DROP COLUMN IF EXISTS cost_usd;

ALTER TABLE generated_images
    DROP COLUMN IF EXISTS cost_usd;
