-- Search fees are included in actual_cost. These columns are evidence only.
ALTER TABLE gateway_usage_ledger
    ADD COLUMN IF NOT EXISTS web_search_requests INTEGER NOT NULL DEFAULT 0 CHECK (web_search_requests BETWEEN 0 AND 100),
    ADD COLUMN IF NOT EXISTS web_search_credits NUMERIC(20, 10) NOT NULL DEFAULT 0 CHECK (web_search_credits >= 0);
