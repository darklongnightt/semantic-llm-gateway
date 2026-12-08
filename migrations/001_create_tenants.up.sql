CREATE TABLE IF NOT EXISTS tenants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    api_key_hash TEXT UNIQUE NOT NULL,
    rbac_tier TEXT NOT NULL DEFAULT 'basic',
    rpm_limit INTEGER NOT NULL DEFAULT 60,
    monthly_token_budget BIGINT NOT NULL DEFAULT 100000,
    tokens_used BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
