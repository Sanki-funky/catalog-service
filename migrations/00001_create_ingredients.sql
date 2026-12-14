-- +goose Up
CREATE TABLE ingredients (
    id         UUID PRIMARY KEY,
    -- The owning company. No foreign key: tenants live in tenant-service's database.
    tenant_id  UUID NOT NULL,
    name       TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    unit       TEXT NOT NULL CHECK (unit IN ('g', 'ml', 'pcs')),
    created_at TIMESTAMPTZ NOT NULL
);

-- One name per tenant, ignoring case ("Milk" and "milk" clash). Because
-- tenant_id comes first, this index also serves every "WHERE tenant_id = ..."
-- query, so tenant_id needs no index of its own.
CREATE UNIQUE INDEX ingredients_tenant_name_key ON ingredients (tenant_id, lower(name));

-- +goose Down
DROP TABLE ingredients;
