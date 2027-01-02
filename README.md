# Multi-Tenant APISIX Dashboard

[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](./LICENSE)

![Instances list — manage multiple Apache APISIX gateways from one dashboard](./docs/en/assets/screenshots/instances.png)

A multi-tenant control plane for [Apache APISIX](https://github.com/apache/apisix), forked from [apache/apisix-dashboard](https://github.com/apache/apisix-dashboard).

Where the upstream dashboard is a single-page app that talks directly to one APISIX Admin API using a shared admin key, this fork adds a **Go backend** in front that provides:

- **User accounts** with bcrypt-hashed passwords and JWT-based login (no more sharing the admin key with everyone).
- **Multiple APISIX instances** registered through the UI — one dashboard, N gateways (staging, prod, per-region, …), each with a built-in **connection tester**.
- **Teams** as the tenancy unit, with per-resource ownership and one-click **team reassignment**. A user can belong to **several teams on one instance**; a developer or viewer with more than one gets a team switcher of their own in the header ("All my teams", or one team, which narrows the lists and is where a new resource goes). A team cannot be deleted while an assignment still names it.
- **Per-instance, per-team roles** — `super_admin`, `instance_admin`, `developer`, `viewer`. The same user can be admin on staging and viewer on prod, and on one instance developer in one team and viewer in another; the UI gates writes per row and hides resources accordingly.
- **Label-based classification** for routes and other resources. Labels are free key/value pairs; a catalogue of known keys and values feeds the filter as a guide, not a rule. Routes filter by label (a key alone or `key:value`), by upstream, and by several teams at once.
- **Route import** from **OpenAPI** and from **WSDL**. The OpenAPI importer asks where routes that name no backend go — an upstream built from the spec's `servers`, an existing upstream or service, or as the spec says — and previews each route's backend before importing; templated paths (`/pets/{id}`) become routes the gateway can match. The WSDL importer turns a SOAP service into one route per operation (matched on the `SOAPAction` header) or a single passthrough route, and handles multi-file ZIP bundles that follow `wsdl:import`.
- **Built-in route testing** — a curl-style request drawer that pre-fills method, path, and host, and for per-operation SOAP routes also seeds the `SOAPAction` header and `text/xml` content type, so any route is testable in one click.
- **Bulk & convenience actions** — batch delete, route duplication, and raw-JSON view/edit for every resource.
- **Overview dashboard** with gateway health and consolidated route/service/upstream counts across all accessible instances.
- **Operational detail where operators look for it** — how many nodes an upstream has and what depends on it, what APISIX's own health checkers have seen (through an optional Control API address per instance), when each certificate expires and who signed it, and the order a route's plugins actually run in, with a per-route priority.
- **Maintenance for super admins** — list and purge the ownership records and instance assignments left behind by earlier deletions.
- **Five languages** — English, German, Spanish, Turkish and Chinese, switchable from the header, including validation messages and the plugin catalogue.

The frontend (React + TanStack Router + Mantine + Ant Design Pro) and most of the resource forms come from upstream; the `api/` directory and the new top-level pages (`login`, `overview`, `instances`, `teams`, `users`) are the multi-tenant additions.

## Try it with Docker

The dashboard ships as one image, `ghcr.io/wboudiche/multi-apisix-dashboard`, published to GHCR on every semver tag `vX.Y.Z` as `:latest`, `:<major>.<minor>` and `:<version>`. It needs an etcd to keep its own data (users, teams, instances, roles) and reaches each APISIX over its Admin API, which you register from the UI.

The image holds what was merged up to its release tag. To run what is on `main` since, build it locally with `docker compose up -d --build` in [`deploy/`](./deploy/); a later `docker compose pull` replaces that build with the published `:latest`.

```sh
docker run -d -p 8080:8080 \
  -e ETCD_ENDPOINTS=http://etcd:2379 \
  -e JWT_SECRET="$(openssl rand -hex 32)" \
  -e ADMIN_PASSWORD=change-me \
  ghcr.io/wboudiche/multi-apisix-dashboard:latest
```

Open <http://localhost:8080/ui>. `JWT_SECRET` (at least 32 bytes) is required; the container refuses to start without it. `ETCD_ENDPOINTS` accepts a comma-separated list. The Admin URL you register must be resolvable from the container (`http://apisix:9180` on a shared docker network, not `localhost`).

### Or bring up the whole demo stack

[`deploy/docker-compose.yml`](./deploy/docker-compose.yml) runs the dashboard with its own etcd and two APISIX gateways, ready to register. Host ports 8080, 9080 and 9081 must be free (the repo's e2e stack binds 9080 by default).

```sh
cd deploy
cp .env.example .env
printf 'JWT_SECRET=%s\n' "$(openssl rand -hex 32)" >> .env
docker compose up -d             # add --build to run this checkout instead of the release
```

| Service | Host port | Inside the network |
|---|---|---|
| `dashboard` | 8080 | — |
| `apisix` (gateway 1) | 9080 | Admin API `http://apisix:9180` |
| `apisix2` (gateway 2) | 9081 | Admin API `http://apisix2:9180` |
| `etcd` | — | `http://etcd:2379`, shared, one prefix per gateway |

Open <http://localhost:8080/ui>, log in with `admin` and the `ADMIN_PASSWORD` from `.env` (default `admin`), then add both gateways on the **Instances** page with the internal Admin URLs above and the demo key from [`deploy/apisix/apisix_conf.yml`](./deploy/apisix/apisix_conf.yml). Give each a **Gateway URL** too (`http://apisix:9080`, `http://apisix2:9080`, the gateways' traffic port inside the network): the route tester sends its request there, from the dashboard's container. Reset, rebuild and the rest are in [`deploy/README.md`](./deploy/README.md).

### Or on Kubernetes

[`deploy/kubernetes/`](./deploy/kubernetes/) installs the dashboard, and APISIX with its official Helm chart: a standard instance, a standard cluster or a decoupled cluster.

## Develop locally

To work on the dashboard itself you need: Docker (for APISIX + etcd), Node 22 + pnpm 10, and Go 1.22+ (which downloads the toolchain `api/go.mod` declares on first build, unless `GOTOOLCHAIN=local`).

```sh
# 1. Bring up APISIX + etcd
docker compose -f e2e/server/docker-compose.yml up -d

# 2. Build and run the Go backend (port 8086, JWT auth in front of APISIX)
mkdir -p bin
go build -C api -o ../bin/api ./cmd
PORT=8086 \
  ETCD_ENDPOINTS=http://localhost:2379 \
  JWT_SECRET="$(openssl rand -hex 32)" \
  ADMIN_PASSWORD=admin \
  ./bin/api &

# 3. Install JS deps and start the Vite dev server (port 5173)
pnpm install --frozen-lockfile
pnpm dev
```

Open <http://localhost:5173/ui> and log in with `admin / admin`. Change the password immediately from the user menu.

Wondering which Docker file does what? See [Docker in this repo](./docs/en/development.md#docker-in-this-repo).

See [`docs/en/development.md`](./docs/en/development.md) for the full dev setup, including how to run multiple APISIX instances and how the auth/proxy flow works.

## Architecture

```
┌──────────────┐   JWT Bearer   ┌────────────────┐  X-API-KEY  ┌──────────────┐
│   Browser    │ ─────────────▶ │  Go backend    │ ──────────▶ │  APISIX A    │
│  React SPA   │  X-Instance-ID │  (Gin, :8086)  │             │  (:9180)     │
│              │  X-Team-ID     │                │             └──────────────┘
└──────────────┘                │  + etcd        │             ┌──────────────┐
                                │   (users,      │ ──────────▶ │  APISIX B    │
                                │   teams,       │             │  (:9181)     │
                                │   instances,   │             └──────────────┘
                                │   roles,       │                    ...
                                │   ownership,   │
                                │   labels)      │
                                └────────────────┘
```

The dashboard never holds an APISIX admin key in the browser — it ships only JWTs. The backend looks up the target instance by `X-Instance-ID`, attaches that instance's admin key server-side, and proxies the request.

**Code the gateway runs.** A route's `script` and `filter_func`, any plugin's `_meta.pre_function`, the `serverless-pre-function` and `serverless-post-function` plugins, `body-transformer` and `ai-prompt-template` (whose templates are Lua) run code given in the configuration, inside the gateway and with its rights: such code can reach any upstream, read the whole configuration and call the Admin API. The dashboard lets only an admin of the instance set them; a developer may keep what an admin set, unchanged. Enabling these plugins in a gateway's `config.yaml` still gives whoever may write them there the gateway's rights. Some other plugins act with those rights without running code: `file-logger` appends to any file the gateway may write, `ext-plugin-*` hand their settings to the plugin runner installed; enable them only where that is meant.

## Versioning

This project is an independent fork of [`apache/apisix-dashboard`](https://github.com/apache/apisix-dashboard): the resource UI derives from upstream, while the multi-tenant features (Go backend, JWT auth, teams, instances, per-instance roles) live on `main`. Releases use independent semver (`vMAJOR.MINOR.PATCH`) on the fork's own cadence rather than mirroring upstream tag-for-tag; the first release is `v0.1.0`.

### APISIX compatibility

The dashboard speaks the APISIX **Admin API v3**: it reads the `{ "list": [...], "total": N }` list response (see `src/config/req.ts`) and carries no v2 (`node`/`nodes`) fallback, so **Apache APISIX 3.x is required — 2.x is not supported**. Within the 3.x line, the supported floor is set by the newest Admin API resources the UI surfaces:

| Capability | Minimum APISIX |
| --- | --- |
| Core resources (routes, services, upstreams, consumers, ssls, global_rules, plugin_configs, protos, stream_routes, consumer_groups) | 3.0 |
| `secrets` resource | 3.1 |
| Consumer `credentials` resource | 3.11 |

So core resource management works against **APISIX 3.0+**, while the full feature set (including consumer credentials) needs **3.11+**, through the current stable **3.16**. CI runs the e2e suite against a pinned **`apache/apisix:3.16.0-debian`** — see [`e2e/server/docker-compose.yml`](./e2e/server/docker-compose.yml). To move the tested line, bump that pin and cut a new fork release.

## Contributing

This fork is public and accepts contributions. See [CONTRIBUTING.md](./CONTRIBUTING.md) and [CODE_OF_CONDUCT.md](./CODE_OF_CONDUCT.md).

## Trademark

APISIX® is a registered trademark of The Apache Software Foundation. This project is an **independent fork** of `apache/apisix-dashboard` and is **not affiliated with, endorsed by, or sponsored by** the Apache Software Foundation. The name "Multi-Tenant APISIX Dashboard" describes what the project does — provide a multi-tenant dashboard for Apache APISIX — and is used in accordance with [Apache's trademark guidelines for downstream projects](https://www.apache.org/foundation/marks/).

## License

[Apache License 2.0](./LICENSE) — same as upstream. See [NOTICE](./NOTICE) for attribution.
