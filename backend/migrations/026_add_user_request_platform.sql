ALTER TABLE user_requests
ADD COLUMN IF NOT EXISTS platform TEXT NOT NULL DEFAULT 'knotorious';
