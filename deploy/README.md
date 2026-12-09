# Deploy: demo stack

Runs the published dashboard image with one etcd and two APISIX gateways.
Only the dashboard and the gateways' traffic ports reach the host; the
APISIX Admin API is reachable solely from the dashboard container.

For Kubernetes, see [`kubernetes/`](./kubernetes/).

## Features

This demo stack includes support for:

- **Multi-tenancy**: User accounts, teams, JWT authentication
- **Multiple APISIX instances**: Manage multiple control planes from one dashboard
- **Per-instance roles**: Users can have different roles on different instances
- **Resource ownership**: Routes, services, upstreams tagged with team ownership
- **Node supervision**: Monitor the servers of a decoupled cluster (CP+DP) or of a standard cluster
- **Route testing per node** (Phase 4): Test route propagation across specific nodes or all nodes to diagnose configuration sync issues

### Route Testing per Node

Phase 4 adds per-node route testing to help troubleshoot propagation failures in decoupled mode.

**Prerequisites**: Data-plane nodes must have `gateway_url` configured. Without it, the node will not appear in the route test target selector. Testing one node is open to whoever may test the route; testing all nodes is the super admin's.

**Use case**: When a route works on some nodes but fails on others, use the route test drawer to:
1. Test the route on a specific node to isolate the failure
2. Test the route on all nodes simultaneously to compare results
3. Review the divergence banner if nodes return different status codes

**Safety**: The "All Nodes" test mode sends the request to every node at once, so it accepts GET, HEAD and OPTIONS only and refuses any other method (POST, PUT, DELETE, PATCH, TRACE, a custom one) to avoid running a change N times.

| Service | Host port | Inside the network |
|---|---|---|
| dashboard | 8080 | — |
| apisix (gateway 1) | 9080 | Admin API `http://apisix:9180` |
| apisix2 (gateway 2) | 9081 | Admin API `http://apisix2:9180` |
| etcd | — | `http://etcd:2379` |

## Start

`docker compose up -d` pulls the last release. It holds what was merged up to
its tag: to run `main`, build it (see below), and keep in mind that a later
`docker compose pull` replaces that build with the release.

Host ports 8080, 9080 and 9081 must be free. The repo's own e2e stack
(`e2e/server/docker-compose.yml`) binds 9080 by default (plus 9180, 9181 and
2379); if it is running, start it with `E2E_GATEWAY_PORT` set elsewhere, stop
it, or remap this stack's ports first.

```sh
cp .env.example .env
printf 'JWT_SECRET=%s\n' "$(openssl rand -hex 32)" >> .env
docker compose up -d
```

Open <http://localhost:8080/ui> and log in with `admin` and the
`ADMIN_PASSWORD` from `.env` (default `admin`). Change it from the user menu.

## Register the gateways

Go to **Instances** and add both, using the internal Admin URLs above. The
demo admin key for both is `edd1c9f034335f136f87ad84b625c8f1` (see
`apisix/apisix_conf.yml`). Replace it before exposing anything.

Set each one's **Gateway URL** to its traffic port inside the network,
`http://apisix:9080` and `http://apisix2:9080`. The route tester sends its
request from the dashboard's container to that address: without it a test
answers "Instance has no gateway_url configured", and `localhost` there is
the dashboard itself. Not the Admin port 9180, which has no routes.

## Clusters: supervising their servers

In APISIX's decoupled mode, one control plane (CP) holds the Admin API and
the data planes (DP) serve the traffic. You register the CP as the instance,
with the deployment type **Decoupled cluster**, and tell the dashboard where
its DPs are, its **nodes** (super admin only), in the **Node discovery** field:

- **Manual list** — you declare each DP in the instance's **Manage nodes**
  page.
- **Automatic: read from DNS** — you give one DNS name, and each of its
  addresses is a node. They come and go by themselves. This is the choice for
  [Kubernetes](./kubernetes/).

The dashboard then reads each DP's **Control API**. It never writes to it.

A **standard cluster** is several full gateways on the same etcd cluster and
prefix. Register one of them with the deployment type **Standard cluster**, and
all of them, that one included, as its nodes. Its Admin API is the reference
for configuration sync. Give the other nodes their **Admin API URL** too, and
the dashboard configures the cluster through one of them when the first is
down. This does not apply to nodes found by DNS.

### Try it on this stack

```sh
docker compose -f docker-compose.yml -f docker-compose.decoupled.yml up -d
```

This adds a CP and two DPs on the stack's network. Register
`http://apisix_cp:9180` (same demo admin key as above) as a **Decoupled
cluster**, then add two nodes:

| Node | Control API URL | Gateway URL |
|---|---|---|
| dp1 | `http://apisix_dp1:9090` | `http://apisix_dp1:9080` |
| dp2 | `http://apisix_dp2:9090` | `http://apisix_dp2:9080` |

`docker-compose.decoupled.yml` is for trying the feature: it polls every
10 s, confirms a drift after one sync, reminds about a disabled node after
one day, and turns `NODE_ALLOW_LOOPBACK` on. Do not use it as a production
template, and do not rename it `docker-compose.override.yml`: compose would
then load it on every plain `docker compose up`.

### Local demo next to the e2e stack

For development against a backend running on the host, `demo/` adds a CP and
two DPs, and a second standard gateway (`gw1b`), to the e2e stack's network and
registers everything:

```sh
docker compose -f e2e/server/docker-compose.yml up -d
docker compose -f deploy/demo/docker-compose.multinode.yml up -d
# the backend, on the host, with NODE_ALLOW_LOOPBACK=true
deploy/demo/register-instances.sh
```

The script registers the two e2e gateways (the first as the standard
cluster `cluster-standard`, with nodes `gw1` and `gw1b`), the `cluster-decoupled` instance with
nodes `dp1` and `dp2`, and a `/demo` route answered by both DPs
(`curl http://127.0.0.1:19082/demo`). It can be run again safely. Stop one DP
with `docker compose -f deploy/demo/docker-compose.multinode.yml stop dp2`
and watch the cluster turn orange.

`gw1b` publishes its Admin API too: once `cluster-standard` has a route, a service or
an upstream, the dashboard checks that `gw1b` holds the same configuration, and goes
on configuring the cluster through it while `gw1` is stopped
(`docker compose -f e2e/server/docker-compose.yml stop apisix`).

In `config.yaml`, `deployment` (its `role`, `etcd`, `admin`) is a top-level
key: nested under `apisix`, APISIX ignores it and starts a traditional
gateway looking for etcd on `127.0.0.1`.

### What each data plane needs

The Control API is off by default and listens on loopback when on. In each
DP's `config.yaml`:

```yaml
apisix:
  enable_control: true
  control:
    ip: 0.0.0.0   # loopback by default: the dashboard could not reach it
    port: 9090
```

**Keep the Control API on an internal network.** It has no authentication
and accepts writes (plugin reload, garbage collection). Only the dashboard
should reach port 9090: never publish it on the host or the internet, and
on Kubernetes restrict it with a [NetworkPolicy](./kubernetes/apisix-network-policy.yaml).

The dashboard compares each DP with the CP's Admin API, so the CP must be
registered with a working admin key. Only the etcd config provider is
covered: DPs running `config_provider: yaml` cannot be compared.

### What the states mean

The Nodes table explains them in tooltips. In short:

- **Reachable**: the Control API answers with a 2xx. It does not prove the DP
  serves traffic.
- **Gateway up**: the gateway port gives any HTTP response, a 404 included.
  The listener runs; that does not prove routes work. **ERROR** means the
  TLS handshake failed: give the node an HTTP gateway URL if its HTTPS port
  has no certificate for the address used.
- **In sync**: the DP holds the configuration the CP holds, for routes,
  services and upstreams. It signals a divergence, not its cause.
  `drift_pending` is normal right after a change; `drift` is confirmed over
  several syncs and turns the cluster orange.
- A node whose last check is older than three poll intervals reads as
  **unknown**.
- Only a route test on a node proves that a given route is served there.

### Maintenance

To take a DP out for maintenance, **disable** its node instead of deleting
it: it is no longer polled nor counted, and the cluster stays green. The
node keeps the date it was disabled, and past `NODE_DISABLED_REMINDER_DAYS`
(7 by default) the Nodes tab, the overview and the instance list warn about
it, so a node forgotten after maintenance stands out. Enable it again to
resume supervision.

### Settings

The dashboard reads these from its environment. `docker-compose.yml` passes
`NODE_BLOCK_CGNAT` and `NODE_BLOCKED_CIDRS` from `.env`; to set another one,
add it to the `dashboard` service's `environment` as well, since a variable
in `.env` alone does not reach the container.

| Variable | Default | Role |
|---|---|---|
| `NODE_POLL_INTERVAL` | `30s` | Reachability and traffic check |
| `NODE_SYNC_INTERVAL` | `60s` | Configuration comparison with the CP |
| `NODE_SCHEMA_INTERVAL` | `5m` | Plugin list comparison |
| `NODE_POLL_TIMEOUT` | `3s` | Timeout of each request to a node |
| `NODE_POLL_CONCURRENCY` | `10` | Nodes polled at the same time |
| `NODE_MAX_BODY_BYTES` | `67108864` (64 MiB) | Largest configuration list accepted; past it the type reads `too_large`. A guard, not a memory budget: lists are decoded one entry at a time, so a large list costs little memory and the limit can be raised safely |
| `NODE_DRIFT_CONFIRMATIONS` | `2` | Syncs before a difference is a confirmed `drift` |
| `NODE_MAX_PER_INSTANCE` | `50` | Nodes per instance |
| `NODE_DISABLED_REMINDER_DAYS` | `7` | Days before a disabled node is flagged |
| `NODE_TEST_TIMEOUT_SEC` | `10` | Timeout of the manual connection test |
| `NODE_ALLOW_LOOPBACK` | `false` | Allow `127.0.0.1` and `::1`. Needed for local development and e2e, where DPs run on loopback |
| `NODE_BLOCK_CGNAT` | `false` | `true` refuses node addresses in `100.64.0.0/10`, allowed by default because some Kubernetes pod networks and overlays such as Tailscale use it |
| `NODE_BLOCKED_CIDRS` | empty | Extra ranges refused to nodes, comma-separated; a single address counts as that address alone |

Whatever these say, a node address is never allowed in link-local ranges
(where cloud metadata lives, `169.254.169.254` included, in any IPv6 form),
`0.0.0.0/8`, multicast or broadcast. Private ranges (RFC 1918, `fc00::/7`)
are allowed: that is where DPs live.

Every `NODE_*` setting is read strictly: the dashboard refuses to start,
naming the variable, on a number that is not a whole number (`1O0` with a
letter O, `8MiB`, `10s`), a boolean other than `true`/`false`/`1`/`0`/`yes`/`no`,
a duration it cannot read, a range that is neither a CIDR nor an address,
and a number or a duration that is zero or negative. A duration is written as
`500ms`, `30s` or `5m`, and a timeout under a second is kept as written. An
unset variable takes its default.

## Build the image from this checkout

```sh
docker compose up -d --build
```

The `build` context is the repository root, so the `Dockerfile` there is
used instead of pulling from GHCR.

The `Dockerfile` names no Go version and builds with `golang:alpine`, the
newest. Docker reuses the copy it already holds: if the build stops on
`go.mod requires go >= ...`, that copy is older than the code needs, and
`docker compose build --pull` fetches the current one.

## Reset

```sh
docker compose down -v
```

Removes the etcd volume, including every user, team and registered instance.

Keep `.env` in place until the stack is torn down, since the `JWT_SECRET`
check in the compose file runs on every compose command, including `down`.
