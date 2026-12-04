-- Build images are no longer kept for good (image retention): a build whose
-- images were removed can't be deployed or rolled back to again. NULL: its
-- images are still on the host.
ALTER TABLE builds ADD COLUMN images_removed_at TIMESTAMPTZ;
