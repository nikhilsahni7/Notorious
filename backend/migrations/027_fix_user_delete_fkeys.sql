-- Fix foreign keys referencing users(id) that lacked ON DELETE behavior,
-- which caused single and bulk user deletion to fail with FK constraint errors.

ALTER TABLE password_change_requests
    DROP CONSTRAINT IF EXISTS password_change_requests_processed_by_fkey;

ALTER TABLE password_change_requests
    ADD CONSTRAINT password_change_requests_processed_by_fkey
    FOREIGN KEY (processed_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE user_requests
    DROP CONSTRAINT IF EXISTS user_requests_reviewed_by_fkey;

ALTER TABLE user_requests
    ADD CONSTRAINT user_requests_reviewed_by_fkey
    FOREIGN KEY (reviewed_by) REFERENCES users(id) ON DELETE SET NULL;

