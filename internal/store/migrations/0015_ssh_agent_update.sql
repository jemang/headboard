-- When someone asked this agent to update itself from Headboard. The agent
-- learns it from its next sync. Cleared once it reports the new version.
ALTER TABLE ssh_agents ADD COLUMN update_requested_at TEXT;
