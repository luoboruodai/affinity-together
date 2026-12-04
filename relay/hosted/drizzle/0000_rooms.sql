CREATE TABLE rooms (
  id TEXT PRIMARY KEY,
  invite TEXT NOT NULL,
  owner TEXT NOT NULL,
  owner_session TEXT,
  expires INTEGER NOT NULL,
  version INTEGER NOT NULL DEFAULT 0,
  state TEXT NOT NULL
);
--> statement-breakpoint
CREATE INDEX room_expiry ON rooms(expires);
