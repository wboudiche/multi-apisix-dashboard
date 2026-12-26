# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

**Multi-Tenant APISIX Dashboard** — a fork of `apache/apisix-dashboard` that adds a Go backend in front of APISIX's Admin API to provide user accounts, JWT auth, multiple APISIX instances, teams, per-instance roles, and resource ownership.

Two moving parts in this repo:

- **`api/`** — Gin-based Go backend. Persists users/teams/instances/roles/labels/ownership in etcd under the `/apisix-dashboard` prefix. Proxies `/api/v1/apisix/admin/*` to whichever APISIX instance the request targets, attaching that instance's admin key server-side.
- **`src/`** — React SPA (TanStack Router + Mantine + Ant Design Pro). The browser never sees an APISIX admin key — only JWTs from the Go backend.

Package manager is **pnpm@10.10.0** (pinned). Node 22, Go as declared in `api/go.mod` (currently `go 1.26.0`; the toolchain auto-fetches the version `api/go.mod` declares; the workflows and the image build with the newest Go - `go-version: stable`, `golang:alpine` - and treat that line as a floor, which the `backend` job also builds with; no version is written anywhere else).

## Commands

### Frontend

```sh
pnpm dev          # vite dev server :5173 (proxies /apisix/admin/* and /api/* to the backend, see port note below)
pnpm build        # tsc -b && vite build
pnpm lint         # eslint --max-warnings=0
pnpm lint:fix     # eslint --fix
pnpm test         # vitest run (unit tests, *.test.ts(x) next to the code; typed by tsconfig.test.json, not tsconfig.app.json)
pnpm e2e          # playwright test
```

Single unit test: `pnpm test src/apis/nodes.test.ts` (add `-t '<name>'` to filter by test name).

`tsc -b` checks four projects: the app, the Node-side config (`tsconfig.node.json`), the unit tests (`tsconfig.test.json`, which loads jest-dom's matchers through `vitest.setup.ts`) and `e2e/`. Vitest and Playwright only transpile: a test left out of these is never type-checked.

Vitest runs every file under `happy-dom` (`vitest.config.ts`). A test that reads files with `node:fs` and `new URL(..., import.meta.url)` needs a `// @vitest-environment node` line at the top, because happy-dom's `URL` global is not one `node:fs` accepts (see `src/config/locale-keys.test.ts`).

Single E2E spec: `pnpm e2e e2e/tests/multi-instance.spec.ts` (`--headed`, `--debug`, `--ui` as needed).

### Backend

```sh
go build -C api -o ../bin/api ./cmd
go test  -C api ./...
go test  -C api ./internal/services -run Label
```

Run the backend:

```sh
PORT=8086 ETCD_ENDPOINTS=http://localhost:2379 ADMIN_PASSWORD=admin ./bin/api
```

**Port note:** the default `PORT` in `api/internal/config/config.go` is `8080`, but the dev server proxies to `:8086`, where CI also runs the backend: export `PORT=8086`. For a backend elsewhere, start the dev server with `DEV_BACKEND_URL` (`DEV_BACKEND_URL=http://127.0.0.1:9000 pnpm dev`) rather than editing `vite.config.ts`.

### Stack bring-up

```sh
docker compose -f e2e/server/docker-compose.yml up -d   # APISIX :9180 + etcd + Keycloak 127.0.0.1:8180
go build -C api -o ../bin/api ./cmd                     # build backend
PORT=8086 ETCD_ENDPOINTS=http://localhost:2379 ./bin/api &
pnpm install --frozen-lockfile && pnpm dev              # frontend :5173
```

Open <http://localhost:5173/ui>, log in with `admin / admin`.

The e2e compose publishes its etcd on the host at `:2379` (container `server-etcd-1`), and that is the etcd the locally-run backend uses. The `deploy/` compose is a separate, self-contained stack that consumes the published image; its etcd is not published.

Every port the e2e stack publishes can be moved when the host already uses one — a busy port stops the whole container, so a Prometheus on `:9090` takes the gateway's Admin API down with its Control API (#344): `E2E_GATEWAY_PORT` (9080), `E2E_ADMIN_PORT` (9180), `E2E_CONTROL_PORT` (9090), `E2E_ADMIN2_PORT` (9181), `E2E_ETCD_PORT` (2379), `E2E_KEYCLOAK_PORT` (8180, bound to `127.0.0.1` like the Control API's 9090; `E2E_KEYCLOAK_URL` overrides the address the specs use). `deploy/` has `DASHBOARD_PORT`, `GATEWAY_PORT`, `GATEWAY2_PORT`.

Setting the port is enough: `e2e/utils/stack.ts` builds every address the suite and the seed use from these, and `compose-ports.test.ts` holds the compose defaults to the same numbers. The `E2E_*_URL` variables still override it, for a run whose stack is not on this host. Two things do not follow automatically — the backend's `ETCD_ENDPOINTS`, and anything you put in a `.env`: docker compose reads `.env` from the compose file's own directory (`e2e/server/`), while the suite's dotenv reads the repo root.

## Architecture

### Request flow

```
Browser ──/api/v1/login (POST)──▶ Go backend (:8086) ──▶ etcd /apisix-dashboard/users/
            │                                                 │ bcrypt verify
            │ ◀── { access_token, refresh_token, expires_in } ┘ + jwt.sign(HS256, JWT_SECRET)
            │
            │ Authorization: Bearer <jwt>
            │ X-Instance-ID: <inst-id>
            │ X-Team-ID:     <team-id>
            ▼
       Vite proxy ──/apisix/admin/*──▶ Go backend ProxyHandler
                                            │  AuthMW   → reject 401 if bad/expired JWT
                                            │  RBACMW   → reject 403 if user has no role on instance
                                            │           → reject 403 if viewer + non-GET
                                            ▼
                                        Instance lookup → X-API-KEY injection → APISIX:9180
```

The browser **never** has the APISIX admin key. It's stored in etcd alongside the `Instance` record and attached by the backend at proxy time.

### The Go backend (`api/`)

```
api/
├── cmd/main.go                          ← Gin server wiring
└── internal/
    ├── config/         ← env-driven config (PORT, ETCD_*, JWT_SECRET, ADMIN_PASSWORD)
    ├── models/         ← Instance, User, Team, UserInstance, Role, Ownership, Label
    ├── services/       ← business logic + etcd persistence
    │   ├── etcd.go     ← thin etcd client (GetJSON / PutJSON / List / Delete)
    │   ├── auth.go     ← login, JWT generate/validate, user CRUD, per-instance role
    │   ├── team.go
    │   ├── instance.go
    │   ├── admin_api.go ← CallAdminAPI, the one function that calls an instance's Admin API (handlers: adminGet)
    │   ├── cluster_admin.go ← the Admin APIs of a standard cluster's servers: failover order, verification
    │   ├── ownership.go ← per-resource team ownership on each instance
    │   ├── label.go    ← label key/value catalog (+ _test.go); offered by the filter, not enforced on writes
    │   ├── idp.go      ← Keycloak connections + the registry of clients created through them
    │   ├── instance_grouping.go ← the departments and regions of the instances, and which of the two is used
    │   ├── keycloak.go ← Keycloak Admin REST client (service-account token, create/read/delete client)
    │   ├── node.go / node_poll.go / node_guard.go / cluster_health.go / dns_nodes.go ← node supervision (see below)
    │   └── overview.go ← cross-instance aggregation
    ├── cache/          ← in-memory NodeStatusCache written by the node poller
    ├── probe/          ← concurrency slots for user-triggered probes: a `NodeGuard` with `ProbeSlots` (node and route tests) takes them, the poller does not
    ├── handlers/       ← HTTP layer (one per resource + proxy.go for APISIX passthrough)
    ├── middleware/
    │   ├── auth.go     ← Bearer JWT validation, sets userID/username/role on context
    │   └── rbac.go     ← per-instance role check; viewer is GET-only
    └── utils/auth.go   ← bcrypt + JWT helpers
```

**etcd keyspace owned by the backend** (all under `/apisix-dashboard/`):

```
/users/<userID>
/teams/<teamID>
/instances/<instanceID>
/user_instances/<userID>/<instanceID>   ← role + teams for that pair
/ownership/<instanceID>/<resourceType>/<resourceID>
/labels/<key>
/roles/<name>
/nodes/<instanceID>/<nodeID>                       ← supervised nodes of an instance
/nodes/<instanceID>/__idx_{name,url}/<sha1>        ← uniqueness index (holds the owning nodeID)
/config/admin_initialized
/config/instance_grouping               ← the mode, the departments, the regions, a revision
/idps/<idpID>                           ← Keycloak connection, service-account secret included
/idp_clients/<idpID>/<keycloakUUID>     ← a client the dashboard created (never its secret)
```

Anything that lists `/nodes/<instanceID>/` must skip `/__idx_` keys (`NodeService.ListNodes` does).

**Static UI** — when `UI_DIR` is set the backend serves that directory under `/ui` (`handlers/spa.go`, registered as `NoRoute`); anything outside `/ui` stays a JSON 404. Unset in dev. The root `Dockerfile` builds the SPA and the binary into one image (`ghcr.io/wboudiche/multi-apisix-dashboard`, pushed by `.github/workflows/docker.yml` on `vX.Y.Z` tags); `deploy/docker-compose.yml` runs it with etcd and two APISIX.

The backend does **not** read or write APISIX's own `/apisix/` prefix in etcd. APISIX's data lives separately, accessed only through its Admin API.

**Role model** (`models/models.go`):

| Role | Permissions |
|---|---|
| `super_admin` | `*` — global, never narrowed by instance assignments |
| `instance_admin` | all `<resource>:*` on the assigned instance |
| `developer` | routes/services/upstreams/consumers/consumer_groups/stream_routes on the instance |
| `viewer` | `<resource>:read` only |

The effective role is **per (user, instance)**, not global. The same user can be admin on staging and viewer on prod.

**JWT** — HS256, signed with `JWT_SECRET`. Access tokens expire in 15 min; refresh tokens in 7 days. The backend has no token revocation list — logout is client-side only. Rotating `JWT_SECRET` invalidates all live tokens.

### The frontend (`src/`)

New top-level pages on top of upstream:

```
src/routes/
├── login/index.tsx       ← username/password form, POSTs /api/v1/login
├── overview/index.tsx    ← gateway health, global resource matrix, instance connectivity
├── instances/index.tsx   ← CRUD APISIX instances (Admin URL + admin key registered here)
├── teams/index.tsx       ← CRUD teams
├── users/index.tsx       ← CRUD users, per-instance role + team assignments
└── settings/index.tsx    ← tabs: password policy, identity providers (Keycloak), OIDC clients, clusters grouping
```

All other resource pages (routes, services, upstreams, consumers, ssls, …) come from upstream but are edited to support labels, team-ownership chips, and viewer-role write-gating.

**Two axios clients coexist** — be careful which one you reach for:

- **`src/apis/client.ts`** (`apiClient`) — JWT-authenticated. Injects `Authorization: Bearer <jwt>`, `X-Instance-ID`, `X-Team-ID`. Response interceptor auto-refreshes once on 401, otherwise redirects to `/ui/login`. **Use this for `/api/*` calls to the Go backend** (users, teams, instances, overview, etc.).
- **`src/config/req.ts`** (`req`) — kept from upstream. Prefixes `/apisix/admin`, serializes the `filter` qs quirk, normalizes empty-list `{}` → `[]`. **Use this for APISIX Admin API resource calls** (routes, services, upstreams, etc.). It does NOT inject the admin key anymore — that happens in the Go backend's proxy layer.

**Auth state** (`src/stores/auth.ts`):

- jotai atoms `accessTokenAtom` / `refreshTokenAtom` / `tokenExpiryAtom` / `currentUserAtom` that wrap localStorage so writes also trigger React re-renders.
- `isAuthenticatedAtom` is derived: true iff access token present and not expired.
- `logoutActionAtom` clears tokens + user; the router then redirects to `/ui/login`.
- Signing out renders the current page once more, outside the app shell, before the login page replaces it. A read it starts then goes out with no token, and its 401 ends the session by reloading the tab: a query a page starts on its own waits for an account (`enabled: !!currentUser`, as `teamsQueryOptions`, `useInstancesHealth`, `useClusterQuery` and the nodes pages do). The overview's own timer and the APISIX resource lists still read once at sign-out.

**Instance + team state** (`src/stores/instance.ts`, `src/stores/team.ts`):

- `currentInstanceIdAtom` persists to `localStorage` key `instance:current_id`.
- `currentTeamIdAtom` persists to `team:current_id:<instanceID>` — team selection is scoped to the active instance.
- Both are read by the request interceptor in `apiClient` to populate `X-Instance-ID` / `X-Team-ID`.

**Permission gating** (`src/hooks/usePermission.ts`):

- Derived atom returns `{ role, isViewer, isAdmin, isSuperAdmin, canCreate, canEdit, canDelete, canAccessRoute(path) }`.
- `super_admin` shortcircuits (never narrowed by instance assignments).
- Otherwise: look up the user's `UserInstance` record for `currentInstanceIdAtom`, fall back to `user.role`.
- Use this hook anywhere you'd otherwise check the user's role manually — it has the per-instance logic, the nav-gating logic (`SUPER_ADMIN_ONLY` paths like `/users`, `/instances`, `/teams`), and the developer-resource allowlist baked in.
- `/settings` is not super-admin only: it is `ADMIN_ONLY`, open to an admin of the current instance, and the page shows the tabs the role gets (`settingsTabsFor`, `src/components/page-slice/settings/tabs.ts`). The password policy, the identity providers and the clusters grouping stay the super admin's; an instance admin sees only **OIDC clients**, the clients created for that instance. The backend checks each endpoint on its own.

### Data fetching

TanStack Query is still the data layer. Route `loader`s call `queryClient.ensureQueryData(...QueryOptions(deps))`. The `src/apis/` directory has one file per resource (upstream pattern preserved) plus new files: `auth.ts`, `client.ts`, `instances.ts`, `teams.ts`, `users.ts`, `overview.ts`, `labels.ts`, `route-test.ts`, `idps.ts`, `instance-grouping.ts`. `src/apis/hooks.ts` is still the registry combining `genDetailQueryOptions` + `genListQueryOptions` + `genUseList`.

### Schemas & types

Zod schemas in `src/types/schema/apisix/` remain the source of truth for APISIX resource shapes. Form payload schemas derive via `.omit(...).extend(...)`. For multi-tenant types (User, Team, Instance, Role), see the matching `src/apis/*.ts` files — those are hand-typed TS interfaces that mirror `api/internal/models/models.go`.

### UI composition

- **Mantine** for the app shell, modals, notifications, and most multi-tenant pages.
- **Ant Design Pro** (`@ant-design/pro-components`) for the data tables on resource list pages. Wrap antd subtrees in `<AntdConfigProvider>` (`src/config/antdConfigProvider.tsx`).
- **React 19** — the antd v5 patch (`@ant-design/v5-patch-for-react-19`) is imported globally in `main.tsx`.
- Forms use `react-hook-form` against Zod schemas. Resource-specific bodies in `src/components/form-slice/FormPart<Resource>/`. New: `FormWizard` for multi-step flows, `RouteTestDrawer`, `ImportRoutesModal` (OpenAPI), `LabelFilter`, `BatchDeleteBtn`.
- **State**: jotai for global, MobX with `mobx-react-observer` (SWC plugin in `vite.config.ts`) for reactive form/UI state, TanStack Query for server state. No Redux.

### i18n

Languages: `en` (source of truth), `de`, `es`, `tr`, `zh`. Files under `src/locales/<lang>/common.json`.

ESLint enforces no-literal-string, no-unknown-key (keys must exist in `en/common.json`), no-text-as-children/attribute, and `local/interpolation-data` (`eslint-rules/interpolation-data.ts`: a `t()` call passes every `{{placeholder}}` of its `en` text, and nothing the text does not interpolate — the plugin's own rule of that name reads a `data` option i18next calls do not have, #326). **Don't hardcode user-visible strings.** That holds outside JSX too: `local/no-prose-literal` (`eslint-rules/`) refuses a sentence written as a string anywhere in `src/` — a zod message, a step's label, a thrown error. Where there is no `t`, write the key: a schema's message is a key under `form.validation.` and the field shows it through `errorText` (`src/utils/error-text.ts`) — `requiredString(key)` (`src/utils/zod.ts`) for a string that must be filled, and zod's own "Required" is already that kind of key (`src/config/zod-errors.ts`); a util calls `i18n.t` from `@/config/i18n`. A custom Vite plugin (`vite-plugin-i18n-progress.ts`) reports translation coverage during dev/build.

Attributes (`label`, `placeholder`, `title`, `aria-label`, …) are checked on every screen, not only JSX text (#328). A literal there that is not a sentence — an example address, a value the gateway spells — gets an `eslint-disable-next-line i18next/no-literal-string` with the reason beside it. That rule only sees what sits in JSX; a label in an object built above the `return` is `local/no-prose-literal`'s to report (#364), when it begins like a sentence — a capitalised word and what follows, or an acronym and a word in lower case. One that does not is still yours to put through `t()`.

**Every key in `en` must exist in all five languages** — `locale-keys.test.ts` checks the bundles against each other, so a new key needs its four translations in the same change (#362). The same test reads every string under one of `en`'s namespaces out of every file under `src/` and fails on one `en` does not hold, and fails on a key in `en` that no file reads (dead keys cost four translations each). It reads them from the syntax tree, with the same reading of a key argument as the lint rules (`eslint-rules/key-argument.ts`): a key quoted in a comment is not a read, every key handed to `t()` is held to `en` whatever it looks like, and a key built from a template (``t(`sources.${label}`)``) reaches the keys of that shape, read off the call itself.

Interpolations are **not** escaped: `escapeValue: false` is set once in `src/config/i18n.ts`, because React escapes what it renders and the two together turned every slash into `&#x2F;` (#341). Don't re-add it per call.

Two authoring quirks worth knowing:

- **Write keys out at the call site.** `t(cond ? 'a.b' : 'c.d')` is fine — eslint's `i18n/no-unknown-key` does not descend into a ternary, but `locale-keys.test.ts` reads every dotted name out of the source and fails on one `en` does not hold. `t(someVariable)` is not: neither can see it, and `local/readable-key` (`eslint-rules/readable-key.ts`) refuses it — `<Trans i18nKey={key}>` and `keys.map(t)` too (#365). Where a variable key is the design, the call carries an `eslint-disable-next-line local/readable-key` saying where the keys it can be are spelled, and they must be spelled somewhere in `src/` as literals — a table, as in `src/config/role-labels.ts` — or the dead-key check fails on them. A template key starts on a whole segment (`sources.${x}`, not `sour${x}`).
- **No spread in `t()` options.** `t('k', { name, ...opts })` used to crash `i18n/no-unknown-key` and the whole lint run with it; `patches/@m6web__eslint-plugin-i18n.patch` fixes the crash, and a `no-restricted-syntax` rule still refuses the spread, because the options inside one are never checked (#343).

### E2E (Playwright)

Specs in `e2e/tests/*.spec.ts`. POM pattern: each resource has `e2e/pom/<resource>.ts` with `locator` / `assert` / `goto` helpers. Worker-scoped auth fixture in `e2e/utils/test.ts` logs in once per worker.

A table cell is addressed with `uiCell` / `uiCellsShowing` (`e2e/utils/ui`), not `getByRole('cell', { name })`: a row's name is also in the name of the checkbox that selects it, so a name matched by substring is two cells. ESLint refuses the latter anywhere under `e2e/` (#372).

Multi-tenant tests of note: `multi-instance.spec.ts`, `route-test.spec.ts`, `routes.reassign-team.spec.ts`, `routes.request-override.spec.ts`, `routes.proxy-e2e.spec.ts`. Some need a second APISIX (the e2e compose's `apisix2` service, which shares `e2e/server/apisix_conf.yml` with the first gateway) or the Go backend running on `:8086`. The Keycloak specs (`settings.identity-providers.spec.ts`, `routes.keycloak-client.spec.ts`) need the compose's `keycloak` service, which takes a minute to import its realm: wait for `http://127.0.0.1:8180/realms/apis` to answer 200.

Default target is the dev server, `http://localhost:5173/ui/`; override via `E2E_TARGET_URL`. The e2e stack serves no UI: `:9180` is the Admin API only.

`stream_routes.show-disabled-error.spec.ts` is the one spec that restarts the gateway — it takes stream mode away, restarts APISIX, and puts it back. It runs on CI and is skipped elsewhere unless `E2E_ALLOW_RESTART=1`, and it refuses outright unless the gateway it would restart is the one reading the config file it would edit. Compose names its project after the directory holding the compose file, which is `server` for every checkout, so running it from a worktree would otherwise restart the stack another checkout started (#290).

## Conventions enforced by tooling

- **ASF license header** required on every `.ts`/`.tsx` and source file in `src/` and `e2e/` (`headers/header-format` ESLint rule). Go files have a similar comment-block header. `pnpm lint:fix` inserts the JS/TS one. **Do not remove these — they're required by Apache 2.0 §4(b) since the project is a derivative.**
- **Single quotes** only in JS/TS (no template literals as substitutes).
- **Imports**: `simple-import-sort` orders them; `unused-imports` removes dead ones. Path aliases: `@/*` → `src/*`; in E2E, `@e2e/*` → `e2e/*` and `@/*` → `src/*`.
- **Strict TS** with `noUnusedLocals`, `noUnusedParameters`, `verbatimModuleSyntax` — use `import type` for type-only imports.
- **React rules**: `react/jsx-curly-brace-presence` forbids `{'string'}`; `react/self-closing-comp` enforced.
- `pnpm lint --max-warnings=0` — warnings fail the build. `lint-staged` runs `pnpm lint:fix` on staged JS/TS via husky.

## Commit messages

Conventional Commits, extended for this fork's scope:

```
<type>(<scope>): <summary>
```

- type ∈ `build | ci | docs | feat | fix | perf | refactor | test`
- scope ∈ upstream (`route | upstream | consumer | ssl | plugin | common`) **or** multi-tenant (`auth | user | team | instance | role | label | overview | api`) **or** a dependency update (`deps | deps-dev`)
- summary: imperative, lowercase, no trailing period, ≤100 chars/line

Body required for everything except `docs:` and must explain *why*. See [CONTRIBUTING.md](./CONTRIBUTING.md) for the full spec including breaking-change footers.

A pull request opened by Dependabot takes its header from `.github/dependabot.yml` (`build(deps)`, `build(deps-dev)`, `ci(deps)`) and is excused two rules, the body that explains why and the 100 characters — see CONTRIBUTING.md. Don't raise those two on it in review; the bump itself is reviewed like any change.

## Things to watch for when working in this code

- **Debug logging in the backend is loud and unconditional** (`auth.go`, `rbac.go` log JWT secret prefixes, token prefixes, every validation and RBAC decision via `log.Printf("[DEBUG ...")`). Gate behind a log level before deploying to anything non-local.
- **`UserID` quoting fallbacks in `middleware/rbac.go`** (three successive lookups with different quote-stripping/wrapping). This is a workaround for inconsistent etcd keys written by earlier bugs. Do a migration pass, then remove.
- **`JWT_SECRET` is required and validated at startup** — the backend `log.Fatal`s if it is empty, equal to the legacy default `your-secret-key-change-in-production`, or shorter than 32 bytes. The quickstart recipe generates one with `openssl rand -hex 32`.
- **`X-Team-ID` is client-controlled** for admins. A non-admin can only name one of the teams of their assignment (`UserInstance.TeamIDs`): another team is refused with `team_not_assigned`, none means all of their teams for a read and their only team for a create — a create with several teams and none named is refused with `team_required` (`handlers/caller_scope.go`). Records written before #301 hold a single `team_id`; `UserInstance` reads both shapes. The "admin" status is sourced from `UserInstance.Role`, not the JWT global role — only `super_admin` is honored from the JWT.
- **Resource-type RBAC** is enforced in `handlers/proxy.go` via `models.HasResourcePermission(effRole, resourceType, "read"|"write")`. A `developer` is limited to the resource types in `models.RolePermissions[RoleDeveloper]` (routes/services/upstreams/consumers/consumer_groups/stream_routes); they cannot write to `ssls`, `global_rules`, `plugin_configs`, `secrets`, etc. Keep the role-table in `models.go` aligned with APISIX path segments (plural where APISIX is plural).
- **Team-owned types** are `models.TeamScopedResources`: the developer's six plus `plugin_configs`, `ssls` and `protos` (#455), which only an admin writes. For those the proxy filters a non-admin's lists (and paginates them itself), refuses another team's detail, records the team selected on create and drops it on delete; the client keys their lists by team (`TEAM_OWNED_LISTS`, `src/apis/hooks.ts`). One with no owner is admin-only — objects created before a type joined the set stay so until an admin gives them a team from the detail page (`ReassignTeamAction`). `global_rules` and `plugin_metadata` are instance-wide on purpose (they act on all traffic); `secrets` are not team-owned yet: `/secrets/<manager>/<id>` has two segments and an ownership record keys one.
- **Keycloak connections** (Settings → Identity providers, `handlers/idp.go`, `idp_clients.go`). The service-account secret (`admin_client_secret`) stays server-side: no response, error or log line carries it (`has_secret` says one is stored), and an update that leaves it empty keeps it. `base_url`, `realm` and `admin_client_id` cannot change without entering the secret again; once the connection has clients, `base_url`, `realm` and `client_id_prefix` cannot change at all, nor can an instance that has clients be unlinked (`services/idp.go`, `Update`). A created client's secret is never stored: create returns it once, "use" reads it again from Keycloak. What keeps a client's secret in its own team is the proxy: a non-admin's POST or PUT of a route, service, consumer (or its credential), consumer group or plugin config that newly attaches a registry client - the `client_id` of any of its plugins (openid-connect, authz-keycloak and its `audience` alias, ...) that the stored resource did not already name - is refused (403, `oidc_client_other_team`) unless the client's team is the resource's: its recorded owner, or for a new one the team the write records (`checksPluginClients`, `oidcClientRefused`, `handlers/proxy.go`). A detached client has no team; a client id the registry does not hold is not checked; a client already on the resource stays, so it can still be edited after its client is detached or its route reassigned (#464). It guards the attachment, the `client_id` a plugin acts on, not a secret pasted into a free-text field. "use" answers a non-admin early by the same rule: with `?route=<id>` (the route form, once the route is saved) the client must be of that route's team, without it (an unsaved route, the quick page) of the acting team; the picker filters its list the same way. The picker is on route forms only: a service or a stream route has the plugin's own fields. A client's team is the live owner of its route. A developer creates a login client only when `developers_can_create` is on, on a route that has a host, with the redirect host inside the connection's `redirect_domains` (none set = no developer login clients); token clients need none of that, and admins are not bound by the domains. The proxy strips `create_time`/`update_time` from route writes and answers 400 to a route body that is not exactly one JSON object, because a client is tied to its route by `route_create_time`; deleting a route detaches its clients, which makes them admin-only. The OIDC clients tab's status comes from the routes that name a client's `client_id` in their `openid-connect` plugin ("No route" when none does), not from the route a client was made for. Deleting an instance drops its clients from the registry and unlinks it from every connection; the clients stay in Keycloak (their ids are logged). Created clients keep Keycloak's default full scope (R6): their tokens carry the user's realm roles. Every created client has an audience mapper putting its own id in `aud`, and the route gets `claim_validator.audience: { required: true, match_with_client_id: true }` (`applyClientCredentials`), so a route takes only its own client's tokens - without them it took any token of the realm, another team's included (403 for another client's token). The e2e stack's Keycloak (`keycloak` service, realm `apis` from `e2e/server/keycloak/realm-apis.json`) is what `routes.keycloak-client.spec.ts` and `settings.identity-providers.spec.ts` run against. The `discovery` and `introspection_endpoint` a created client writes into the route use the connection's `gateway_base_url` when set, `base_url` otherwise; the backend's own Keycloak calls always use `base_url`. Changing `gateway_base_url` neither locks nor asks for the secret again, and routes already saved keep their address (one address per instance is #460). Keycloak must give the same issuer at both addresses. In the e2e stack the gateway reaches it at `http://keycloak:8080` (`127.0.0.1:8180` is the container's own loopback): the client credentials spec sets that as the gateway address, and the compose pins Keycloak's hostname so a token fetched from the host carries the issuer the gateway reads.
- **Quick route, "Keycloak token"** (`src/components/page/QuickRouteForm.tsx`, `quick-route-keycloak.ts`, `form-slice/FormPartRoute/QuickKeycloakSection.tsx`, `quick-keycloak.ts`, `ClientSecretDialog.tsx`). The access choice for an API called by another backend: a bearer-only `openid-connect` on the route (JWKS by default) and client credentials on, with no browser login (that stays in the advanced form). A new client is saved as a chain: the route is POSTed disabled and without the plugin, the client is created for it, then the route is PUT again with `openid-connect` and the status asked for. It is a PUT of the posted body, not a PATCH: the backend proxy forwards only GET/POST/PUT/DELETE. If a step fails the route is deleted, never left open without its plugin; after a failure past client creation an admin's cleanup also deletes the client (matched on `client_id` + `route_id` + `idp_id`), a developer's cannot, so the client stays listed as "no route" for an admin; if the route delete itself fails the route stays disabled and the message links it. Reusing a client reads it first and POSTs the route once. The secret is shown once in `ClientSecretDialog` and lives in its component state only - never in the saved draft or a mutation cache; the token endpoint shown is the gateways' address for Keycloak (`gateway_base_url`). With no consumer, the rate limit for this access counts by IP.
- **Departments and regions** (Settings → Clusters grouping; `docs/spec-regroupement-clusters.md`, cited as `grouping spec §x.y`). The instances are grouped by one of the two, for the whole dashboard (`InstanceGrouping.Mode`, departments by default). An instance holds a group for each (`department_id`, `region_id`) and a `city`, its nodes none: changing the mode writes no instance, and going back finds every group again. The form asks and sends the fields of the mode only, the city with the regions only; on an update, an absent field is unchanged and an empty one is cleared, so an edit sends only those that were changed: the group held may be one the form has not read yet, which it shows as none. An id that is in no list reads as none, and is not a fault. Both lists and the mode are one record, written with `UpdateJSON` against its `revision` (409 `grouping_changed`), so read the instances before that call, not in its callback. A group left out of a save is deleted, unless an instance is in it (409 `group_in_use`, which names them); a list left out is refused (400), and an empty one is not. `GET /api/v1/settings/instance-grouping` is open to every account; the `PUT` is the super admin's.
- **Two axios instances**: `req` for APISIX resource calls, `apiClient` for `/api/v1/*` calls to the Go backend. Mixing them up means the wrong headers (or no JWT) on a request — easy to do, hard to spot.

## Node supervision (decoupled mode and standard clusters)

The authoritative design is `docs/spec-dp-node-supervision-v3.0-FINAL.md` (French); code comments cite it as `spec v3.0 §x.y`. Standard clusters, DNS nodes and Kubernetes are `docs/spec-clusters.md` (`clusters spec §x.y`), which replaces its standard cluster rule. Read the relevant section before changing behavior.

**Model.** `Instance.Type` is `standard` or `decoupled`; an empty value means `standard`. In decoupled mode the **CP** is registered as the instance (Admin API + key). It serves no traffic and its `control_api_url` is never read, so the instance form does not ask for it nor send it: the one held is kept, for when the instance becomes a gateway again. DPs have no Admin API and never self-register, so the operator **declares** them as `Node`s under that instance (`control_api_url` required, `gateway_url` optional). Any instance may carry nodes, up to `NODE_MAX_PER_INSTANCE`. A `standard` instance whose `node_source` is `static` or `dns` is a **standard cluster**, however many nodes it has: full gateways on one etcd prefix, all declared as nodes, the registered one included; its Admin API is the sync reference. A record with no `node_source` takes it from its type and nodes (`Instance.Source`), and one with no `type` is answered as `standard` (`Instance.DeploymentType`: never answer `Type` as it is stored); a first node on a plain standard instance makes it `static`. On the client, `deploymentOf` / `deploymentFields` (`src/apis/instances.ts`) translate between the two fields and the three kinds of deployment.

**Configuring a standard cluster through any of its servers** (clusters spec §4). A node of a standard cluster has an `admin_api_url`, required by the forms and optional for the API, and an `admin_key` of its own, required with it and again when the address changes (400 `admin_key_required`): a key goes with an address, and is sent to no other (`adminTarget.key`). The cluster has none of its own: `Instance.AdminKey` is the key of the Admin API at `Instance.AdminAPIURL`, which is one server's, so a node's write hands its key over (`givesKey`, `services/node.go`) and an update of the cluster takes it from the node (`refusesClusterKey`, `handlers/instance.go`: 409 `admin_api_not_a_node`, `admin_key_of_node`). A node is answered through `Node.WithoutSecrets`, never as it is stored. With DNS there is one key, the Service's. `CallAdminAPI` tries the instance's own Admin API, then those of its enabled, verified nodes (`ClusterAdmin.targets`, `services/cluster_admin.go`). A read moves on when there is no answer or a 502/503/504; a write moves on only when no connection was made, and one that was sent with no answer is never replayed: 502 `write_outcome_unknown`, which `req.ts` shows as a toast instead of the gateway-down banner. A server is used only once its routes, services and upstreams were read identical to the cluster's (`verified_admin_api_url`, which must equal `admin_api_url`, and `verified_against`, which must be the cluster's own Admin API, normalized; written by the backend only, read by `services.AdminAPIVerified`): without that check, a server on another etcd would receive the cluster's routes. So a cluster given another Admin API needs no write to its nodes: every server is verified again before it is used. A different one is refused when it is added (409 `different_configuration`), and after two differing syncs it is no longer used. A server enabled again is verified again first. An empty cluster verifies nothing. An Admin API is one instance's or one cluster server's, never both (409 `admin_api_in_use`, which `force` does not override; a cluster of declared servers is refused itself when its own is another instance's, since it is its first server's): two instances on one configuration would have separate rights. `TestConnection` asks the instance's own address only; `CheckConnected`, which the status comes from, fails over, 5 s an address. `/instances/health` checks the instances side by side within `healthBudget` (25 s, `handlers/instance.go`: four Admin APIs that do not answer, at 5 s each; a cluster with more of them reads Unknown), on slots of its own (`probe.HealthSlots`, apart from the overview's) and with one check of an instance shared by every account asking (`healthChecks`): one its budget cuts short is `Unknown` (`not_read`), not `Disconnected`. These calls go through the node guard, unlike the instance's own.

**Nodes found by DNS** (clusters spec §5). With `node_source: dns`, of either type, each address of `node_dns` (`host:port` of the Control API, a Kubernetes headless Service) is a node; `node_dns_gateway_port` gives them a gateway address, and with `node_dns_scheme: https` the certificate is checked against the name (`Node.TLSName`). Nothing is stored: `services/dns_nodes.go` asks at each poll cycle and keeps the answer in memory for the readers. So read an instance's nodes with `NodeService.NodesOf` / `ListNodes` / `GetNode`, which give either kind; `StoredNodes` is for what is entered by hand. These nodes cannot be edited (409 `nodes_from_dns`), and leaving `static` with stored nodes needs `drop_static_nodes`. No address found by DNS is ever sent the admin key, so there is no failover among them. A name that does not exist and one with no address are critical with two reasons, `dns_failed` and `dns_empty`, which Go's resolver does not tell apart: `dns_lookup.go` reads the response code. A lookup that fails (`dns_failed`) makes the poller forget no node, nor its state or drift counters (`listNodes` answers an error); a name with no address (`dns_empty`) has none left. A node's name, which is its id, is a keyed digest of its address (`node-7f3a2c`), because every role reads it; `node_dns` itself is the super admin's (`trimInstance`). Past `NODE_MAX_PER_INSTANCE`, the rest is counted in `nodes_left_out`. `POST /api/v1/nodes/resolve` tries a name from the form.

**Supervision is strictly read-only.** The backend only reads DP Control APIs (`/v1/healthcheck`, `/v1/routes|services|upstreams`, `/v1/schema`). Never add a write to a Control API: it is unauthenticated.

**Flow:**

```
NodePoller (services/node_poll.go), started in cmd/main.go
  ├─ re-scans instances every NODE_POLL_INTERVAL, starts one goroutine per instance (no Admin API call while it has no enabled node), stops those of deleted ones
  └─ per instance, three tickers:
       poll   (NODE_POLL_INTERVAL, 30s)   → Control API reachability + gateway traffic probe → node state
       sync   (NODE_SYNC_INTERVAL, 60s)   → id→revision listings vs CP Admin API, key by key (fallback: largest agreeing node group)
       schema (NODE_SCHEMA_INTERVAL, 5m)  → plugin schema fingerprint
           ↓ writes (merging only its own sections)
  cache.NodeStatusCache (in memory, key "<instanceID>/<nodeID>"; empty after a restart until the first cycle;
                         a state checked more than 3 x NODE_POLL_INTERVAL ago reads as unknown, set by SetStaleAfter in main.go)
           ↓ read by
  handlers/node.go (Nodes page) · services/cluster_health.go → overview (cluster_health + read-only Nodes[] per CP row)
```

- The overview gets the poller's cache through `overviewService.WithNodeSupervision(...)` in `main.go`. Node handlers receive the poller as a `NodeProber`, and `ProbeNodeNow` runs right after a create, a URL change or a re-enable, detached from the request, until the poller stops (`NodePoller.stopped`): `Stop` would otherwise wait for it. Its comparison of the node's configuration is shown and counts for nothing: only the scheduled syncs, a sync interval apart, keep the reference's listing and advance the drift counters (`syncConfig` with no node), and the syncs of one instance run one at a time (`lockSync`).
- Node states are `unknown | healthy | degraded | unreachable | disabled`. `degraded` carries a `degraded_reason` (`control_api_down` / `gateway_down` / `gateway_tls_error`), set by `computeNodeState` with the state and shown in words by `NodeStatusBadge`. `cluster_health` (`healthy | degraded | critical | unknown | absent`) is separate from the instance `status` enum, which stays `Connected | Disconnected | Unknown`. `critical` means no node has its traffic channel `up`.
- Disabled nodes (`Enabled=false`) are neither probed nor counted. Their last-known sections stay readable, `last_check_at` keeps the date of the last real check, and `disabled_reminder` is computed server-side after `NODE_DISABLED_REMINDER_DAYS` (default 7). A node created disabled is dated from its creation. Read a node's status through `services.NodeStatusOf`, not from the cache: whether a node is disabled is its record's to say, and the cache follows one poll cycle behind.
- `last_error` says why the Control API or the gateway of a node failed, an HTTP status other than 2xx from the Control API included.
- A node is tested when it is created, given another Control API address or enabled again. It is saved either way; the answer carries `connection_warning` when it did not answer, which the Nodes page shows. `POST .../test` is a 200 whatever it found: read `reachable`.
- Uniqueness of name (case-insensitive) and normalized URL is enforced through etcd `PutJSONIfAbsent` index keys, not by scanning. A conflict returns `NodeConflictError`, which names the conflicting node. `NodeService` depends on the `NodeStore` interface so tests can run against an in-memory fake (`NewNodeServiceWithStore`). An edit claims the new name and address before it gives the old ones up, once its record is written. A create counts the nodes again once it has written its own, and gives it up past `NODE_MAX_PER_INSTANCE`; once its slots are claimed, a change goes on to its last write even when the caller leaves (`writeContext`), so that no slot is left to nobody, and so do the writes that go with an instance's update (`DropAdminAPIs`, `CascadeDeleteNodes`). The same request made again finishes what a failure of these left, although it is compared with the saved instance: a decoupled instance's nodes are read for an Admin API at each of its updates, not only the one that made it decoupled (`settleNodes`, `handlers/instance.go`); the first node of a plain instance sets its `node_source` with `UpdateJSON` (compare-and-set on the record as it is then), never by writing back the whole record read before.
- `Node.Enabled` (bool) replaced the older `status: "active"|"disabled"` string, and there is no read-time migration: a node stored before that change reads as disabled. The handler defaults an omitted `enabled` to `true` on create and leaves it unchanged on update.
- **RBAC:** the node endpoints (`/api/v1/instances/:id/nodes...`) are `super_admin` only, because they carry addresses and `last_error`. Every role on an instance reads its cluster through `GET /api/v1/instances/:id/cluster` (`handlers/cluster.go`), which carries states only. It sits behind `rbac`, which checks the role on the `X-Instance-ID` instance, so the handler refuses (400) a path `:id` that differs from it for anyone but a super admin. The overview's payload is the same for every user (#330), so `handlers/overview.go` (`overviewFor`) strips the cluster fields and nodes from it for anyone but a super admin. Trim a copy (`OverviewData.WithoutNodes`), never the shared value.
- `services.SummarizeCluster` is the one place that counts nodes by state and computes `cluster_health` with its `cluster_reason` (`no_traffic`, `node_down`, `drift`). `/instances/health`, the overview and `/cluster` all go through it, by `NodeList.Summarize`, which adds `dns_failed` and `dns_empty`.
- **SSRF guard:** `NodeGuard` in `node_guard.go` runs the node policy on write (`ValidateURL`: no credentials, query or fragment) and in the dialer at every connection, which stops DNS rebinding. It is for the addresses of nodes: the sync reference, the Admin API, is not read through it. It refuses link-local (cloud metadata), `fd00:ec2::254`, `0.0.0.0/8`, multicast, broadcast, the ranges in `NODE_BLOCKED_CIDRS`, and loopback unless `NODE_ALLOW_LOOPBACK=true` (local dev and e2e need it, their DPs are on `127.0.0.1`). It allows RFC 1918 and `fc00::/7`, where DPs live. CGNAT (`100.64.0.0/10`, the pod network of some Kubernetes clusters) is allowed unless `NODE_BLOCK_CGNAT=true`. Every `NODE_*` setting is read strictly in `config.Load` (`strictEnv`): an unreadable number, boolean or range, and a number or duration that is zero or negative, stops the start with the variable's name, never a fallback to the default. `NodeGuard.Timeout` is a `time.Duration`, so a `NODE_POLL_TIMEOUT` under a second stays one. A bare address in `NODE_BLOCKED_CIDRS` is that address alone. `deploy/docker-compose.yml` passes both from `deploy/.env`. An IPv4 address inside an IPv6 one (NAT64, 6to4, IPv4-compatible, ISATAP) is read out with `internal/netguard`, which the upstream "Test connection" guard (`handlers/upstream.go`, stricter policy) shares; keep the reading there, not a second copy.
- Drift is compared key by key (`node_sync.go`, spec v3.1 §3.7): only keys that stood still at the reference between its last two reads (`refPrev`) count, a key the node holds and the reference does not list is ignored when its revision is above all the reference lists or was seen to delete, and above the one at which that same key is known to be deleted (`aheadOf`, from `refSeen`, in memory, for one Admin API): the node is ahead, where one that missed a delete drifts. Known to be deleted is what a node held at a sync and the CP does not list at the next: a resource changed then deleted between two syncs, or deleted before the backend started. It is kept while a node does not answer or is disabled, which may still hold it. With the CP down the reference is a group of nodes that may be behind, so what the CP listed last does not count as deleted. Each settled differing key has its own counter (`driftCounts`), so continuous writes never confirm a false `drift`, and drift is confirmed at the K+1th sync at the earliest. The status lists the differing ids per type (`config.diff`, 20 at most, those the reference still holds first), which the NodeDrawer shows and "Test propagation" opens. Route revisions come from `orig_modifiedIndex` when present.
- Config listings (node and CP) are decoded one entry at a time (`streamIndexPairs` in `node_poll.go`), keeping only `id` and `modifiedIndex`: memory follows the number of resources, not the body size. `NODE_MAX_BODY_BYTES` (64 MiB) is a guard against an endless body, checked on `Content-Length` and counted while reading (`capReader`), past which the type is `too_large`. Do not go back to `io.ReadAll` + `json.Unmarshal` there: a 42 MiB listing cost 115 MiB that way, 4 MiB streamed. `/v1/schema` is hashed whole and keeps its own 8 MiB bound.
- Every request to a node is built from `NodeEndpoint` / `NodeBaseURL` (scheme, host and path prefix of the stored address, plus a fixed path), never by concatenating the stored string.
- A decoupled instance (`Instance.IsControlPlaneOnly`) does not read its `control_api_url` for upstream health: it is the CP, which serves no traffic, and the Upstreams page then shows no health for it. A standard instance, clustered or not, reads it.
- The backend runs as one replica (`deploy/kubernetes/dashboard.yaml`). A second one would poll every node again, and the lock that orders the writes to a node's record (`NodeService.records`) and the poller's state (drift counters, `refSeen`) are each backend's own.
- A node's record and its name and address slots are written in one etcd transaction (`WriteAll`) when it is deleted or renamed: given up after the record, a slot whose release failed was refused to every node for good.

**Frontend:** node types in `src/apis/nodes.ts`, the Nodes page in `src/routes/instances/$id.nodes/` (the drawer is `-NodeDrawer.tsx`: TanStack Router's file-based routing ignores `-`-prefixed files, so a component file sitting in a route folder must keep the prefix), badges in `NodeStatusBadge` / `ConfigSyncBadge`, the expandable CP rows in `src/routes/overview/index.tsx`, the header's cluster indicator `ClusterHealthDot` (read from the `/instances/health` the header already polls, `useInstancesHealth`, which the instances page shares rather than polling it again; healthy, degraded and critical only), the instance list's `DisabledReminderIcon` and the frame it puts around a standard cluster and its servers, which are hidden until the arrow of its row opens it (`-ClusterServerRows.tsx`, `AdminApiBadge`), the add and edit form (`-InstanceFormModal.tsx`, which does not change the type of an instance that exists - the field is disabled on an edit, the API still takes it - and also creates a standard cluster with its first node, asks that node's Admin API URL, which is the cluster's, with the node, says what each address is for in the deployment mode chosen, labels a cluster's `gateway_url` **Cluster gateway URL**, requires no address of traffic, as the design of #476 (its hint says what is lost without one), asks a decoupled cluster no Control API URL, and leaves the servers of an existing cluster to its Nodes page, with `-NodeDnsFields.tsx` for the nodes found by DNS), the `/nodes` page and the overview's Cluster card for every role (`ClusterPanel` over `useClusterQuery`, both read `/cluster` and show no address; `/nodes` is in `DEVELOPER_RESOURCES` in `usePermission.ts`), the read-only node table shared by the overview's CP rows and those (`ClusterNodesTable`), the 404 hint of a node whose routes are not in sync (`utils/propagation-hint.ts`), and the cluster reason in words in `src/config/cluster-reason.ts`. The Nodes table explains its Gateway, State and Config columns in tooltips (`nodes.help.*`), in the spec's words.

**Test stacks for decoupled mode:**
- `docker compose -f docker-compose.yml -f docker-compose.decoupled.yml up -d` (in `deploy/`) adds a CP and two DPs to the regular deploy stack. Never rename that file to `docker-compose.override.yml`: compose would load it on every plain `up`, and it turns `NODE_ALLOW_LOOPBACK` on.
- The CP and DP APISIX configs are `deploy/apisix/apisix_cp_conf.yml` and `deploy/apisix/apisix_dp_conf.yml`. `deployment` is a top-level key there; nested under `apisix` APISIX ignores it (it did, so these stacks never started). `APISIX_WORKERS` sets the worker count (`auto` otherwise).
- `deploy/demo/` is the light local demo: `docker-compose.multinode.yml` adds, on the e2e stack's network and etcd, a CP and two DPs (one worker each) and `gw1b`, a second standard gateway on the first one's prefix; `register-instances.sh` registers the e2e gateways (the first as the standard cluster `cluster-standard` with nodes `gw1`/`gw1b`), the decoupled cluster `cluster-decoupled` with its nodes and a `/demo` route, idempotently. The backend on the host needs `NODE_ALLOW_LOOPBACK=true`.
- `deploy/kubernetes/` installs the dashboard and, with the official Helm chart, APISIX as each of the three types (clusters spec §6). The release and namespace names are repeated across its files and its README: change them together. A decoupled cluster's control plane and its etcd go in the dashboard's namespace, `apisix-dashboard`, and its data planes in `apisix`, where every pod that serves traffic is; the etcd's policy lets that namespace in (`values-cp.yaml`).

## Phase 4: Route Testing per Node

**Diagnostic use case**: Operators use this feature to identify which data-plane node has a propagation failure — a route that works on some DP nodes but not others in decoupled (CP+DP) mode.

### Target Options

The route test drawer allows testing a route through three targets:

- **`instance`** (default): Tests through the `gateway_url` of the instance record, a cluster's **Cluster gateway URL**. This is the original behavior, preserved for backward compatibility. When the instance has none (`has_gateway` of `/cluster` is false), the drawer does not offer it and starts on the first testable node (`defaultTargetOf`, `src/utils/route-test-target.ts`).
- **`node`**: Tests via a specific node's `gateway_url`. Returns a single result in the multi-response format.
- **`all_nodes`**: Tests via every enabled node that has a `gateway_url` configured. Returns one result per enabled node: those without one are listed last, as skipped (`no_gateway_url`), and do not count in the divergence.

### Restriction: Safe Methods Only for All Nodes

When `target.type === 'all_nodes'`, only safe HTTP methods are accepted: **GET, HEAD, OPTIONS**, read from an allow-list. Any other method (POST, PUT, DELETE, PATCH, TRACE, a custom one) is rejected with HTTP 400 and error code `unsafe_method_for_all_nodes`. This prevents accidental mutations from being executed N times across all nodes.

Single-node tests allow all methods, since the operator explicitly targets one node.

### Divergence Detection

When testing across multiple nodes, the `RouteTestResults` component compares HTTP status codes. If nodes return different status codes, an **orange divergence banner** appears at the top of the results table, warning the operator that responses differ and prompting them to review each node's result.

Divergence is detected by status code only, not response body content. A node that got no answer has no status (the backend leaves an empty field out, a 0 included): its row shows its error and a dash, and it is not compared.

### Test propagation from the NodeDrawer

When a node's `config.state === 'drift'`, the NodeDrawer offers **Test propagation**. The button sets `routeTestPresetAtom` (`src/stores/route-test.ts`) to all nodes for the node's instance, switches to that instance and opens the first differing route the reference still holds (`config.diff.routes.ids[0]` when `held` is above 0), or the route list when none is held: a route deleted at the reference and left on the node has no page, and only a service or an upstream may differ. The next route test drawer opened on that instance starts on all nodes, and drops the preset when it closes.

### API Shape

`POST /api/v1/test-route` accepts an optional `target` field:

```json
{
  "instance_id": "...",
  "route_id": "...",
  "method": "GET",
  "path": "/test",
  "target": {
    "type": "node",
    "node_id": "node-abc"
  }
}
```

When `target` is absent, the endpoint returns the **original single-result shape** (`TestRouteResponse`), preserving backward compatibility. When `target` is present, it returns `RouteTestMultiResponse` with an array of results.

### Error Codes

- **`node_not_found`** (404): the `node_id` is not a node of the route's instance.
- **`node_disabled`** (409): Returned when targeting a disabled node. The node exists but is not currently testable.
- **`node_has_no_gateway`** (422): a `node` target whose node has no `gateway_url`. With `all_nodes`, such a node is listed as skipped instead.
- The drawer translates these codes through `ROUTE_TEST_REFUSALS` in `RouteTestDrawer.tsx`; add a new refusal code there with its key in the five languages.
- **`route_test_host_not_matched`** (400): a non-admin's `Host` header is not a host the route answers for.
- **`unsafe_method_for_all_nodes`** (400): Returned when trying to test an unsafe method (POST/PUT/DELETE/PATCH) with `target.type === 'all_nodes'`.
- **`no_gateway_url`**: Appears in `skipped_reason` when a node has no `gateway_url` configured. The node is included in results but marked as skipped.
- **`no_testable_node`**: the `skipped_reason` of an `all_nodes` test when no enabled node has a `gateway_url`. `skipped_reason` is always a code, which `RouteTestResults` says in words (`SKIP_REASONS`); add a new one there with its key in the five languages.

### Key Files

**Backend** (Go):
- `api/internal/handlers/route_test_handler.go` — fan-out execution, node resolution, target validation

**Frontend** (TypeScript/React):
- `src/apis/route-test.ts` — types and API client functions
- `src/components/RouteTestTargetSelector.tsx` — target selection UI (instance/node/all_nodes), nodes from `src/apis/cluster.ts`
- `src/components/RouteTestResults.tsx` — results table with divergence banner
- `src/components/page/RouteTestDrawer.tsx` — integration into route test drawer
- `src/routes/instances/$id.nodes/-NodeDrawer.tsx` — test propagation hint for drift state

**E2E Tests**:
- `e2e/tests/route-test-per-node.spec.ts` — the drawer's target selector and results, over mocked nodes
- `e2e/tests/nodes.spec.ts` — the Nodes page, each test on an instance of its own (`e2e/pom/nodes.ts`)

### Architectural Notes

- **Backward compatible**: The `target` field is optional. Existing clients that do not send it continue to receive the original single-result response shape.
- **Bounded concurrency**: Fan-out execution reuses `NODE_POLL_CONCURRENCY` (default 10) to limit parallel requests across nodes.
- **Host header**: the drawer sends a `Host` header for a route bound to a host. For a route that has only wildcards (`*.example.com`) it asks a name rather than filling in the pattern, which is no host (`testHostOf`). It reaches the gateway as the request's Host (`setTestHeaders`), on every path: Go's client never sends `Header["Host"]`, and the gateway's own address answered 404 for such a route on every node. A non-admin's must be one of the route's hosts, or of its service's when it has none (`refusesHost`): the gateway chooses a route by host too, and another Host sent the test at another team's route on the same path. Like the check of the path, it does not redo APISIX's matching (priority, vars, a more specific route).
- **Partial failures**: In `all_nodes` mode, one node's timeout or error does not fail the entire request. Each node gets its own result entry with an `error` field if the test failed.
- **No address**: a result on a node that got no answer carries an `error_code` (`timeout`, `unreachable`) for every role, shown in words by `RouteTestResults`; the `error` itself quotes the node's address and goes to the super admin only (`hideNodeAddress`). An answer is kept up to 1 MiB.
- **Security**: Node gateway URLs are subject to the same DNS rebinding guard (`guardedDial`) as instance gateway tests. Only nodes belonging to the target instance can be tested.
- **RBAC**: `instance` and `node` targets are open to whoever may test the route (`mayWriteRoutes`). `all_nodes` is `super_admin` only: 403 `all_nodes_requires_super_admin`. The target selector reads its nodes from `/cluster` (`src/apis/cluster.ts`), which every role on the instance may read and which flags `has_gateway` without giving the address; it offers `all_nodes` to the super admin only. It is controlled by `value` alone: picking "one node" selects the first testable node, so the target is never a node type without a node.
