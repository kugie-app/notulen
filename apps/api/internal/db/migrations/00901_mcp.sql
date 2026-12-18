-- +goose Up
-- MCP server and its OAuth 2.1 authorization server (PRO-2006).

-- Dynamically registered public OAuth clients (RFC 7591). No secrets: every
-- client is public and must use PKCE.
CREATE TABLE mcp_clients (
    id            text        PRIMARY KEY,
    name          text        NOT NULL,
    redirect_uris text[]      NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- An agent's standing grant: one user, one business. Created when the user
-- approves an OAuth client on the consent screen (kind oauth) or creates a
-- personal service token (kind service). Revoking it kills every token.
CREATE TABLE mcp_connections (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id  uuid        NOT NULL REFERENCES businesses(id) ON DELETE CASCADE,
    user_id      uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind         text        NOT NULL CHECK (kind IN ('oauth','service')),
    client_id    text        REFERENCES mcp_clients(id) ON DELETE CASCADE,
    name         text        NOT NULL,
    token_hint   text        NOT NULL DEFAULT '',      -- last 4 chars of a service token
    expires_at   timestamptz,                         -- NULL = until revoked
    last_used_at timestamptz,
    revoked_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mcp_connections_business_idx ON mcp_connections (business_id, created_at DESC);

-- Pending and authorized authorization requests. The code is stored hashed
-- and lives two minutes.
CREATE TABLE mcp_oauth_requests (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id     text        NOT NULL REFERENCES mcp_clients(id) ON DELETE CASCADE,
    redirect_uri  text        NOT NULL,
    resource      text        NOT NULL,
    state         text        NOT NULL DEFAULT '',
    challenge     text        NOT NULL,
    scope         text        NOT NULL DEFAULT '',
    csrf_hash     bytea,
    user_id       uuid        REFERENCES users(id) ON DELETE CASCADE,
    status        text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','authorized','denied')),
    connection_id uuid        REFERENCES mcp_connections(id) ON DELETE CASCADE,
    code_hash     bytea       UNIQUE,
    used_at       timestamptz,
    expires_at    timestamptz NOT NULL DEFAULT now() + interval '10 minutes',
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Access, refresh and service tokens, sha256-hashed. Refresh tokens rotate:
-- each use marks the old one used; reusing a used refresh token revokes the
-- whole connection (token theft detection).
CREATE TABLE mcp_tokens (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    connection_id uuid        NOT NULL REFERENCES mcp_connections(id) ON DELETE CASCADE,
    token_hash    bytea       NOT NULL UNIQUE,
    kind          text        NOT NULL CHECK (kind IN ('access','refresh','service')),
    resource      text        NOT NULL,
    expires_at    timestamptz,
    used_at       timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX mcp_tokens_connection_idx ON mcp_tokens (connection_id);

-- +goose Down
DROP TABLE mcp_tokens;
DROP TABLE mcp_oauth_requests;
DROP TABLE mcp_connections;
DROP TABLE mcp_clients;
