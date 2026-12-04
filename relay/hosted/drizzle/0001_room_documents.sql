ALTER TABLE rooms ADD COLUMN code TEXT;
--> statement-breakpoint
ALTER TABLE rooms ADD COLUMN document TEXT;
--> statement-breakpoint
ALTER TABLE rooms ADD COLUMN ready INTEGER NOT NULL DEFAULT 0;
--> statement-breakpoint
CREATE UNIQUE INDEX room_code ON rooms(code);
