CREATE TABLE accounts (
    id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    username text UNIQUE NOT NULL,
    password_hash bytea NOT NULL,
    is_admin boolean NOT NULL DEFAULT false,
    sync_pending boolean NOT NULL DEFAULT false
);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    account_id integer NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

CREATE TABLE storage_nodes (
    role text PRIMARY KEY CHECK (role IN ('main', 'standby', 'archive')),
    address text NOT NULL,
    ssh_user text NOT NULL,
    root_path text NOT NULL
);

CREATE TABLE entries (
    id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id integer NOT NULL REFERENCES accounts(id),
    parent_id integer REFERENCES entries(id),
    name text NOT NULL,
    folder boolean NOT NULL,
    deleted boolean NOT NULL DEFAULT false,
    version integer NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE NULLS NOT DISTINCT (owner_id, parent_id, name)
);

CREATE TABLE versions (
    entry_id integer NOT NULL REFERENCES entries(id),
    number integer NOT NULL,
    digest bytea NOT NULL,
    size integer NOT NULL,
    pending_data bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (entry_id, number)
);
