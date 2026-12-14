# Migrations

SQL files that change catalog-service's database schema, applied in version order by
[goose](https://github.com/pressly/goose). They are embedded in the binary, and
`catalog-service migrate` applies the ones the database doesn't have yet. In Kubernetes an
initContainer runs it before the API starts. Locally:

```sh
go run ./cmd/api migrate
```

## Adding one

Name the file `<version>_<what it does>.sql`, with the next free five-digit version, for example
`00002_create_products.sql`. Each file has an up part and a down part that undoes it:

```sql
-- +goose Up
CREATE TABLE products (
    id         UUID PRIMARY KEY,
    tenant_id  UUID NOT NULL,
    name       TEXT NOT NULL
);
CREATE INDEX products_tenant_id_idx ON products (tenant_id);

-- +goose Down
DROP TABLE products;
```

[00001_create_ingredients.sql](00001_create_ingredients.sql) is a real example. The tests apply
every migration, roll them all back and apply them again, so a broken down part fails CI.

Rules:

- **Never edit a migration that is on `main`.** dev and prod have already applied it and won't run
  it again. Add a new one instead.
- **Every table gets `tenant_id UUID NOT NULL`** with an index, and no foreign key (tenants live in
  tenant-service's database). See the platform
  [development guide](https://github.com/Sanki-funky/platform/blob/main/docs/development.md).
- **Keep changes backward-compatible.** During a rollout, old pods keep running against the new
  schema. To rename or drop a column: add the new one, deploy code that uses it, and drop the old
  one in a later migration.
- Each file runs in a transaction, so a failed migration leaves nothing half-applied.
