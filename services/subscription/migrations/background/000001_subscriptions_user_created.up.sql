-- ListByEmail reads a user's subscriptions newest first; the index returns them in that order without a sort.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_subscriptions_user_created ON subscriptions (user_id, created_at DESC, id DESC);
