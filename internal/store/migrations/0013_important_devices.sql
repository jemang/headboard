-- Devices an admin marked important. Only these raise the "offline" alert:
-- a tag says what a device is, not that someone must be told when it sleeps.
-- Keyed on the Headscale node id. A device that registers again is a new
-- node and starts unmarked.
CREATE TABLE important_devices (
    node_id    INTEGER PRIMARY KEY,
    created_at TEXT NOT NULL
);
