-- Adds a deleted_at column to post_drafts, generated_images, and
-- generated_videos, mirroring the deleted_at column clients has had since
-- its table was created (see 000005_create_clients_table.up.sql). gorm-gen
-- maps a nullable "deleted_at" TIMESTAMPTZ column to the Go type
-- gorm.DeletedAt, which makes GORM turn a repository's Delete() call into
-- a soft delete (UPDATE ... SET deleted_at = now()) instead of physically
-- removing the row, and automatically excludes soft-deleted rows from
-- every Find/First query.
ALTER TABLE post_drafts
    ADD COLUMN deleted_at TIMESTAMPTZ;

CREATE INDEX idx_post_drafts_deleted_at ON post_drafts (deleted_at);

ALTER TABLE generated_images
    ADD COLUMN deleted_at TIMESTAMPTZ;

CREATE INDEX idx_generated_images_deleted_at ON generated_images (deleted_at);

ALTER TABLE generated_videos
    ADD COLUMN deleted_at TIMESTAMPTZ;

CREATE INDEX idx_generated_videos_deleted_at ON generated_videos (deleted_at);
