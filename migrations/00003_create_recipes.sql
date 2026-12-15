-- +goose Up
-- One version of a product's recipe. Versions never change: editing a recipe
-- adds version N+1, so a sale is always processed with the recipe that
-- applied when it happened.
CREATE TABLE recipes (
    id         UUID PRIMARY KEY,
    tenant_id  UUID NOT NULL,
    product_id UUID NOT NULL REFERENCES products (id),
    version    INTEGER NOT NULL CHECK (version > 0),
    created_at TIMESTAMPTZ NOT NULL
);

-- A product has each version only once. tenant_id first, so the index also
-- serves "WHERE tenant_id = ..." queries. Latest version:
-- ORDER BY version DESC LIMIT 1, which reads this index backwards.
CREATE UNIQUE INDEX recipes_tenant_product_version_key
    ON recipes (tenant_id, product_id, version);

-- What one recipe version uses: "18 g coffee", "150 ml milk".
CREATE TABLE recipe_lines (
    recipe_id     UUID NOT NULL REFERENCES recipes (id),
    tenant_id     UUID NOT NULL,
    ingredient_id UUID NOT NULL REFERENCES ingredients (id),
    -- In the ingredient's unit (g, ml or pcs), as a whole number, so
    -- inventory's arithmetic is exact.
    quantity      INTEGER NOT NULL CHECK (quantity > 0),
    -- Each ingredient appears once per recipe.
    PRIMARY KEY (recipe_id, ingredient_id)
);
CREATE INDEX recipe_lines_tenant_id_idx ON recipe_lines (tenant_id);

-- +goose Down
DROP TABLE recipe_lines;
DROP TABLE recipes;
