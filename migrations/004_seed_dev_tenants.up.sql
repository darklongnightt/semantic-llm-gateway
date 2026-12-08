-- Development seed tenants (idempotent).
-- Raw dev API keys and their SHA-256 hex digests:
--   dev-basic: sk-dev-basic-0001 -> 1272f5126e233bda0b898cf492934be0b8ad0925989cfab3decf85e42e94150c
--   dev-pro:   sk-dev-pro-0001   -> 3c9867b92f3d2140fb219b35dbd5c8a10fedc431db766c67536338a6ebbfa71b

INSERT INTO tenants (name, api_key_hash, rbac_tier, rpm_limit, monthly_token_budget)
VALUES
    (
        'dev-basic',
        '1272f5126e233bda0b898cf492934be0b8ad0925989cfab3decf85e42e94150c',
        'basic',
        30,
        100000
    ),
    (
        'dev-pro',
        '3c9867b92f3d2140fb219b35dbd5c8a10fedc431db766c67536338a6ebbfa71b',
        'pro',
        120,
        1000000
    )
ON CONFLICT (api_key_hash) DO NOTHING;
