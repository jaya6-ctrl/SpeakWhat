ALTER TABLE users ADD COLUMN IF NOT EXISTS bio TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS visibility TEXT NOT NULL DEFAULT 'online' CHECK (visibility IN ('online','invisible'));
ALTER TABLE rooms ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';
ALTER TABLE rooms ADD COLUMN IF NOT EXISTS created_by_user_id UUID REFERENCES users(id);
-- Legacy rows did not store the original creator; use their current owner.
UPDATE rooms SET created_by_user_id=host_user_id WHERE created_by_user_id IS NULL;
ALTER TABLE rooms ALTER COLUMN created_by_user_id SET NOT NULL;
CREATE OR REPLACE FUNCTION set_room_creator() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN NEW.created_by_user_id := COALESCE(NEW.created_by_user_id, NEW.host_user_id); RETURN NEW; END $$;
DROP TRIGGER IF EXISTS room_creator_default ON rooms;
CREATE TRIGGER room_creator_default BEFORE INSERT ON rooms FOR EACH ROW EXECUTE FUNCTION set_room_creator();
CREATE INDEX IF NOT EXISTS rooms_creator_active ON rooms(created_by_user_id) WHERE status='active';
CREATE TABLE IF NOT EXISTS room_favorites (
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 room_id UUID NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY(user_id,room_id)
);
CREATE TABLE IF NOT EXISTS friendships (
 user_a UUID NOT NULL REFERENCES users(id), user_b UUID NOT NULL REFERENCES users(id),
 requested_by UUID NOT NULL REFERENCES users(id),
 status TEXT NOT NULL CHECK(status IN ('pending','accepted')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(user_a,user_b), CHECK(user_a<user_b), CHECK(requested_by IN(user_a,user_b))
);
CREATE INDEX IF NOT EXISTS friendships_b ON friendships(user_b);
CREATE TABLE IF NOT EXISTS user_blocks (
 user_id UUID NOT NULL REFERENCES users(id), blocked_id UUID NOT NULL REFERENCES users(id),
 PRIMARY KEY(user_id,blocked_id), CHECK(user_id<>blocked_id)
);
CREATE TABLE IF NOT EXISTS direct_messages (
 id BIGSERIAL PRIMARY KEY, sender_id UUID NOT NULL REFERENCES users(id), receiver_id UUID NOT NULL REFERENCES users(id),
 client_id UUID NOT NULL, content TEXT NOT NULL CHECK(char_length(content) BETWEEN 1 AND 2000),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), UNIQUE(sender_id,client_id), CHECK(sender_id<>receiver_id)
);
CREATE INDEX IF NOT EXISTS dm_pair ON direct_messages(sender_id,receiver_id,id DESC);
CREATE INDEX IF NOT EXISTS dm_incoming ON direct_messages(receiver_id,sender_id,id DESC);
CREATE TABLE IF NOT EXISTS dm_reads (
 user_id UUID NOT NULL REFERENCES users(id), peer_id UUID NOT NULL REFERENCES users(id),
 last_read_id BIGINT NOT NULL DEFAULT 0, PRIMARY KEY(user_id,peer_id)
);
CREATE TABLE IF NOT EXISTS media_cleanup (
 room_id UUID PRIMARY KEY REFERENCES rooms(id), created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
