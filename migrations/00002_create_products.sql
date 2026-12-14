-- +goose Up
-- A product is something on the menu that the till sells, such as a
-- cappuccino. Its recipe (which ingredients it uses) lives in a separate table
-- added by a later migration, because recipes are versioned.
CREATE TABLE products (
    id          UUID PRIMARY KEY,
    -- The owning company. No foreign key: tenants live in tenant-service's database.
    tenant_id   UUID NOT NULL,
    name        TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    -- Menu price in cents (350 = 3.50 EUR). An integer, so sums are exact.
    price_cents INTEGER NOT NULL CHECK (price_cents >= 0),
    created_at  TIMESTAMPTZ NOT NULL
);

-- One name per tenant, ignoring case ("Cappuccino" and "cappuccino" clash).
-- Because tenant_id comes first, this index also serves every
-- "WHERE tenant_id = ..." query, so tenant_id needs no index of its own.
CREATE UNIQUE INDEX products_tenant_name_key ON products (tenant_id, lower(name));

-- +goose Down
DROP TABLE products;
