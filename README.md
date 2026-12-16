# catalog-service

Šank ingredients, menu products, units and versioned recipes.

## Running

The service needs PostgreSQL. Start one in Docker, then apply the migrations and run the service:

```sh
docker run -d --name catalog-db -p 5433:5432 \
  -e POSTGRES_USER=catalog -e POSTGRES_PASSWORD=catalog -e POSTGRES_DB=catalog_db \
  postgres:19-alpine
go run ./cmd/api migrate
go run ./cmd/api
```

The container uses port `5433` on your machine, so it doesn't clash with a Postgres you may have
installed (that one uses `5432`). The default `DATABASE_URL` points at it. Stop it with
`docker stop catalog-db` and start it again with `docker start catalog-db`; the data stays until you
`docker rm` it.

The server listens on port `8080` and logs JSON to stdout. Stop it with Ctrl+C: it finishes in-flight requests before exiting. A second Ctrl+C stops it immediately.

It also starts while the database is down: `/health/ready` then answers `503` with the database
error, and turns `200` as soon as the database is back.

## Docker

```sh
docker build -t catalog-service .
docker run --rm -p 8080:8080 catalog-service
```

Inside the container, `localhost` is the container itself. To reach the database container from
[Running](#running), put both on one Docker network and use the database container's name as the host:

```sh
docker network create sank-local
docker network connect sank-local catalog-db
docker run --rm -p 8080:8080 --network sank-local \
  -e DATABASE_URL='postgres://catalog:catalog@catalog-db:5432/catalog_db?sslmode=disable' \
  catalog-service
```

The image is built for your machine's architecture. The cluster runs on
`linux/amd64`, so build for that when the image is going there:

```sh
docker build --platform linux/amd64 -t catalog-service .
```

The final image is based on distroless and contains only the binary. It has
no shell, so use `kubectl logs` or `docker logs` instead of exec-ing into it.

## Kubernetes

The Helm chart is in [helm/](helm/). Its defaults in `values.yaml` work on a local
[kind](https://kind.sigs.k8s.io/) cluster. In the cloud, the dev and prod settings come from
`platform/deploy/environments/<env>/catalog-service.yaml`, and CI sets the image. See the platform
[deployment guide](https://github.com/Sanki-funky/platform/blob/main/docs/deployment.md).

To try it locally, run this in the workspace folder (the one that contains `catalog-service/`):

```sh
kind create cluster --name sank
docker build -t catalog-service:dev catalog-service
kind load docker-image catalog-service:dev --name sank
kind load docker-image postgres:19-alpine --name sank   # optional: saves pulling it inside kind
helm upgrade --install catalog catalog-service/helm -n sank --create-namespace --wait
helm test catalog -n sank --logs
kubectl -n sank port-forward svc/catalog 8080:8080
```

After changing the code, rebuild and load the image again, then restart the pods with
`kubectl -n sank rollout restart deploy/catalog`. The tag stays `dev`, so Helm alone doesn't see a change.
Remove the cluster with `kind delete cluster --name sank`.

The Service is called `catalog`, so other services in the same namespace reach it at
`http://catalog:8080`. On shutdown the pod first waits `preStopSleepSeconds` (5 s) so Kubernetes
can stop routing to it, then gets SIGTERM and finishes in-flight requests within `SHUTDOWN_TIMEOUT`.
`terminationGracePeriodSeconds` (30 s) must stay longer than both together.

### Database

The chart runs catalog's own Postgres next to it: a Deployment and a Service called `catalog-db`,
with a 1 GiB volume. The `catalog-db` Secret holds the password and the `DATABASE_URL` built from it.
The chart picks a random password on the first install and keeps it on upgrades, so no password is
in git.

Before the API starts, each pod runs `catalog-service migrate` as an initContainer called `migrate`.
It waits up to a minute for the database, applies the new migrations from [migrations/](migrations/)
and exits. When several pods start at once, a Postgres lock makes them take turns. If a migration
fails, the new pods don't start and the old ones keep serving.

```sh
kubectl -n sank logs deploy/catalog -c migrate                                  # what migrate did
kubectl -n sank exec -it deploy/catalog-db -- psql -U catalog -d catalog_db     # look at the data
```

`helm uninstall` deletes the volume, and with it the data.

To use a database outside the cluster (such as Cloud SQL later), set `postgresql.enabled: false`,
create a Secret with a `DATABASE_URL` key by hand, and set `database.existingSecret` to its name.

## Configuration

Settings come from environment variables. Every one is optional and has a working default, so the service starts with none set. An invalid value stops the service at startup with an error naming the variable.

| Variable           | Default | Meaning                                                 |
| ------------------ | ------- | ------------------------------------------------------- |
| `PORT`             | `8080`  | HTTP port for the API, health checks and metrics        |
| `GRPC_PORT`        | `9080`  | gRPC port, for other services in the cluster. Must differ from `PORT` |
| `LOG_LEVEL`        | `info`  | Minimum log level: `debug`, `info`, `warn` or `error`   |
| `SHUTDOWN_TIMEOUT` | `10s`   | How long in-flight requests get to finish after SIGTERM |
| `DATABASE_URL`     | `postgres://catalog:catalog@localhost:5433/catalog_db?sslmode=disable` | PostgreSQL connection URL. It holds the password, so it is never logged |

[.env.example](.env.example) lists them. For example:

```sh
PORT=9090 LOG_LEVEL=debug go run ./cmd/api
```

To add a setting, add a field to `Config` in [internal/config/config.go](internal/config/config.go) and one `read(...)` line in `FromLookup` (`readSecret(...)` if the value contains a password, so errors don't print it), then document it here and in `.env.example`. If it needs a value in Kubernetes, add it under `config:` in [helm/values.yaml](helm/values.yaml) too.

## Logs

The service writes JSON lines to stdout, so they show up wherever you run it:

```sh
cd catalog-service
LOG_LEVEL=debug go run ./cmd/api
```

Raw JSON is hard to read, so pipe it through `jq` to get pretty, colored output:

```sh
LOG_LEVEL=debug go run ./cmd/api | jq
```

To see only errors:

```sh
go run ./cmd/api | jq 'select(.level == "ERROR")'
```

## API

The REST API is described in [api/openapi.yaml](api/openapi.yaml) (OpenAPI 3.1). So far it has:

| Endpoint            | Purpose                                                        |
| ------------------- | -------------------------------------------------------------- |
| `POST /ingredients` | Add an ingredient: `{"name": "Oat milk", "unit": "ml"}`. Units are `g`, `ml` and `pcs`. |
| `GET /ingredients`  | The tenant's ingredients, sorted by name: `{"items": [...]}`    |
| `POST /products`    | Add a menu product: `{"name": "Cappuccino", "priceCents": 350}`. Prices are whole cents, 0 to 1000000. |
| `GET /products`     | The tenant's products, sorted by name: `{"items": [...]}`       |
| `POST /products/{id}/recipe` | Save a new recipe version: `{"lines": [{"ingredientId": "...", "quantity": 18}]}`. Quantities are whole numbers in the ingredient's unit. |
| `GET /products/{id}/recipe`  | The latest recipe version, or `?version=N`. Each line has the ingredient's name and unit. |

Every API request needs an `X-Tenant-ID` header with the tenant's UUID. Without it, or with an
invalid one, the answer is `400`. This is temporary: once Keycloak is in place, the tenant comes from
the login token. Each tenant only ever sees its own ingredients and products, and names are unique per tenant,
ignoring case (`Milk` and `milk` clash, so the second gets `409`).

```sh
T=0193f3c2-1111-7000-8000-00000000000a
curl -i -X POST http://localhost:8080/ingredients -H "X-Tenant-ID: $T" -d '{"name": "Oat milk", "unit": "ml"}'
curl -s http://localhost:8080/ingredients -H "X-Tenant-ID: $T" | jq
curl -i -X POST http://localhost:8080/products -H "X-Tenant-ID: $T" -d '{"name": "Cappuccino", "priceCents": 350}'
curl -s http://localhost:8080/products -H "X-Tenant-ID: $T" | jq
P=<product id>; C=<coffee id>; M=<milk id>
curl -i -X POST http://localhost:8080/products/$P/recipe -H "X-Tenant-ID: $T" \
  -d "{\"lines\": [{\"ingredientId\": \"$C\", \"quantity\": 18}, {\"ingredientId\": \"$M\", \"quantity\": 150}]}"
curl -s http://localhost:8080/products/$P/recipe -H "X-Tenant-ID: $T" | jq
```

Errors use the problem details format (RFC 9457) with `Content-Type: application/problem+json`:

```json
{"title": "Conflict", "status": 409, "detail": "an ingredient with this name already exists"}
```

`400` means the request itself is malformed (bad JSON, an unknown field, no tenant), `422` means a
value breaks a rule (empty name, unknown unit), and `500` means something failed on our side: the
details are in the log, never in the response. JSON fields are camelCase (`createdAt`).

To view the spec, paste it into <https://editor.swagger.io>, or lint it with
`docker run --rm -v "$PWD/api:/spec" redocly/cli lint /spec/openapi.yaml`.

## gRPC API

Other services in the cluster call catalog over gRPC; the frontend uses REST. The contract is
[api/proto/catalog/v1/catalog.proto](api/proto/catalog/v1/catalog.proto), served on `GRPC_PORT`
(`9080`). So far it has one call:

| Call | Purpose |
| ---- | ------- |
| `sank.catalog.v1.RecipeService/GetRecipe` | One version of a product's recipe (`version` 0 is the latest). inventory-service uses it to deduct a sale's ingredients. |

Every call needs the `x-tenant-id` metadata, the gRPC counterpart of the `X-Tenant-ID` header. Errors
are gRPC status codes: `INVALID_ARGUMENT` (no tenant, a bad id, a negative version), `NOT_FOUND`
(no such product or recipe version) and `UNAVAILABLE` (try again later; the details are in the log).

The server also has the standard [health service](https://grpc.io/docs/guides/health-checking/),
which answers `NOT_SERVING` once shutdown starts, and reflection, so
[grpcurl](https://github.com/fullstorydev/grpcurl) can call it without the `.proto` file:

```sh
grpcurl -plaintext localhost:9080 list
grpcurl -plaintext -H "x-tenant-id: $T" -d "{\"product_id\": \"$P\", \"version\": 1}" \
  localhost:9080 sank.catalog.v1.RecipeService/GetRecipe
grpcurl -plaintext localhost:9080 grpc.health.v1.Health/Check
```

Every call is logged with its method, status code and duration.

### Changing the contract

The Go code generated from the `.proto` file is committed next to it, in the package `catalogv1`.
Other services import it from this module, at a tagged version:
`go get github.com/Sanki-funky/catalog-service@<version>`. After changing `catalog.proto`, regenerate
it with [protoc](https://protobuf.dev/installation/) and its Go plugins installed:

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
go generate ./api/...
```

Only add fields and calls; never change or reuse a field number, because other services may still
use the old one. A breaking change gets a new package, `sank.catalog.v2`.

## Health and metrics

| Endpoint            | Purpose                                                                                                                                                                   |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /health/live`  | `200` with an empty body while the process can answer HTTP. Never checks dependencies. Kubernetes liveness probe.                                                         |
| `GET /health/ready` | `200 {"status":"ok"}` when the service can take traffic, which means the database answers a ping. `503` with the failing checks, or `{"status":"shutting down"}` once shutdown starts. Kubernetes readiness probe. |
| `GET /metrics`      | Prometheus metrics: `http_requests_total` and `http_request_duration_seconds` per route, plus Go runtime and process metrics.                                             |

```sh
curl -i http://localhost:8080/health/live
curl -i http://localhost:8080/health/ready
curl http://localhost:8080/metrics
```

Every request is logged with its method, path, route, status and duration. Health and metrics requests are logged at `debug` level so probes don't flood the logs.

## Layout

```text
cmd/api/                    main: config, logger, wiring, signal handling, the migrate command
internal/config/            environment variables -> Config
internal/domain/            entities and business rules (Ingredient, Unit, Product, Recipe); no SQL or HTTP
internal/tenant/            the request's tenant in its context
internal/usecase/           operations (ingredients, products, recipe versions) and the repository interface they need
internal/adapters/postgres/ connection pool, migrations, the repository implementation (SQL)
internal/web/httpapi/       routes, tenant middleware, REST handlers, health, metrics, request logging, server lifecycle
internal/web/grpcapi/       gRPC handlers, tenant and logging interceptors, gRPC health, server lifecycle
api/openapi.yaml            the REST API contract
api/proto/catalog/v1/       the gRPC contract (catalog.proto) and the Go code generated from it
migrations/                 SQL migrations, embedded in the binary (see its README)
helm/                       Helm chart: Deployment, Service, Postgres, smoke test (helm test)
```

A request goes inward through the layers: the handler reads the JSON and calls the use case, the use
case reads the tenant from the context, applies the domain rules and calls the repository interface,
and the PostgreSQL adapter runs the SQL. See the platform
[development guide](https://github.com/Sanki-funky/platform/blob/main/docs/development.md).

## Tests

```sh
go test ./...
```

The database tests in `internal/adapters/postgres` need a real Postgres and are skipped without one.
With the container from [Running](#running) started:

```sh
TEST_DATABASE_URL=postgres://catalog:catalog@localhost:5433/catalog_db?sslmode=disable go test ./...
```

Each test creates its own empty database on that server and drops it at the end, so the data in
`catalog_db` is never touched.

## CI/CD

[.github/workflows/ci-cd.yml](.github/workflows/ci-cd.yml) runs on every pull request, on every push to `main` (a merged PR) and when started by hand. The whole plan is in `platform/docs/deployment.md`.

- **test:** `gofmt`, `go vet` and `go test -race`, with a Postgres service container for the database tests. It also lints and renders the Helm chart with its defaults and with the dev and prod values from the platform repo (`platform/deploy/environments/<env>/catalog-service.yaml`).
- **build:** builds the Docker image. On a PR the image is thrown away. On `main` it's pushed to Artifact Registry as `catalog-service:<commit SHA>`.
- **deploy-dev** (only on `main`): installs that image into namespace `dev` on GKE with `helm upgrade --install`, using `platform/deploy/environments/dev/catalog-service.yaml`, then runs `helm test`.
- **deploy-prod** (only when started by hand): **Actions → this workflow → Run workflow** on `main`. It deploys an image that's already in the registry to namespace `prod`, with the prod values. Leave `image_tag` empty to deploy the current commit, or give an older full commit SHA to roll back. The job waits until the other teammate approves it in the `prod` environment.

GitHub logs in to Google Cloud without stored keys (Workload Identity Federation). The IDs it needs are organization variables, set from the Terraform output in `platform/infra/terraform`.

Run the same checks locally before pushing, from the workspace folder:

```sh
cd catalog-service
test -z "$(gofmt -l .)" && go vet ./... && TEST_DATABASE_URL=postgres://catalog:catalog@localhost:5433/catalog_db?sslmode=disable go test -race ./...
helm lint helm --strict -f ../platform/deploy/environments/dev/catalog-service.yaml
```

Dependabot ([.github/dependabot.yml](.github/dependabot.yml)) opens weekly PRs that update the actions, Go modules and Docker base images.
