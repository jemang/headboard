-- The browser and system a change or sign-in came from, as the User-Agent
-- header reported it. Beside the address it tells a familiar name on an
-- unfamiliar machine apart. Empty for rows written before this column and
-- for changes made by the CLI or an agent.
ALTER TABLE audit_log ADD COLUMN user_agent TEXT NOT NULL DEFAULT '';
