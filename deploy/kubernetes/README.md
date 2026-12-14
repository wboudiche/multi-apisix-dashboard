# On Kubernetes

The dashboard and APISIX, for the three types of deployment:

| Type | APISIX runs as | Folder |
|---|---|---|
| Standard instance | one pod | [`standard-instance/`](./standard-instance/) |
| Standard cluster | several identical pods | [`standard-cluster/`](./standard-cluster/) |
| Decoupled cluster | one control plane pod, several data plane pods | [`decoupled-cluster/`](./decoupled-cluster/) |

APISIX is installed with its official Helm chart, and configured from the
dashboard. The APISIX Ingress Controller is not used.

You need `kubectl`, Helm, a default storage class, and a network plugin that
enforces NetworkPolicies: with one that does not, such as Flannel alone, any
pod can reach the Control API, which has no password.

The examples use two namespaces, and IPv4: `apisix-dashboard` for the
dashboard, and for the control plane of a decoupled cluster; `apisix` for the
pods that serve traffic, the data planes included. The commands are run from
this folder.

## 1. Install the dashboard

```sh
kubectl create namespace apisix-dashboard
kubectl create secret generic dashboard -n apisix-dashboard \
  --from-literal=jwt-secret="$(openssl rand -hex 32)" \
  --from-literal=admin-password='<choose a password>'
kubectl apply -f dashboard.yaml
```

Finding nodes by DNS came after the v0.5.0 release. Until the next one, build
the image from this checkout, push it to your registry and name it in
`dashboard.yaml`.

Its pod may restart a few times while its etcd starts.

Open it through a tunnel, at <http://localhost:8080/ui>, and log in as `admin`:

```sh
kubectl port-forward -n apisix-dashboard svc/dashboard 8080:80
```

To publish it, put it behind HTTPS: passwords go through it.

## 2. Install APISIX

Once, first of all:

```sh
helm repo add apisix https://charts.apiseven.com
kubectl create namespace apisix
kubectl apply -f apisix-network-policy.yaml
```

Then one of the three:

**Standard instance**

```sh
helm install apisix apisix/apisix --version 3.1.0 -n apisix \
  -f standard-instance/values.yaml
```

**Standard cluster**

```sh
kubectl apply -f standard-cluster/nodes-service.yaml
helm install apisix-cluster apisix/apisix --version 3.1.0 -n apisix \
  -f standard-cluster/values.yaml
```

**Decoupled cluster**

```sh
kubectl apply -f decoupled-cluster/cp-network-policy.yaml
kubectl apply -f decoupled-cluster/nodes-service.yaml
helm install apisix-cp apisix/apisix --version 3.1.0 -n apisix-dashboard \
  -f decoupled-cluster/values-cp.yaml --wait --timeout 15m
helm install apisix-dp apisix/apisix --version 3.1.0 -n apisix \
  -f decoupled-cluster/values-dp.yaml
```

The control plane and its etcd go in `apisix-dashboard`, next to the
dashboard; the data planes in `apisix`, where they read that etcd from the
other namespace.

The names of the releases and of the namespaces are used in several files:
change them everywhere or not at all.

## 3. Register it in the dashboard

The chart generates the admin key. Print it, with `apisix` or
`apisix-cluster` as the release:

```sh
kubectl get secret -n apisix <release>-admin-credentials \
  -o jsonpath='{.data.admin}' | base64 -d
```

For a decoupled cluster, the key is the control plane's, in its namespace:

```sh
kubectl get secret -n apisix-dashboard apisix-cp-admin-credentials \
  -o jsonpath='{.data.admin}' | base64 -d
```

In **Instances**, **Add Instance**:

| Field | Standard instance | Standard cluster | Decoupled cluster |
|---|---|---|---|
| Deployment mode | Standard instance | Standard cluster | Decoupled cluster |
| Node discovery | — | Automatic: read from DNS | Automatic: read from DNS |
| Admin API URL | `http://apisix-admin.apisix.svc.cluster.local:9180` | `http://apisix-cluster-admin.apisix.svc.cluster.local:9180` | `http://apisix-cp-admin.apisix-dashboard.svc.cluster.local:9180` |
| Gateway URL (**Cluster gateway URL** for a cluster) | `http://apisix-gateway.apisix.svc.cluster.local` | `http://apisix-cluster-gateway.apisix.svc.cluster.local` | `http://apisix-dp-gateway.apisix.svc.cluster.local` |
| Control API URL | `http://apisix-control.apisix.svc.cluster.local:9090` | `http://apisix-cluster-control.apisix.svc.cluster.local:9090` | — |
| DNS name and Control API port | — | `apisix-cluster-nodes.apisix.svc.cluster.local:9090` | `apisix-dp-nodes.apisix.svc.cluster.local:9090` |
| Traffic port | — | `9080` | `9080` |

For a cluster, **Resolve** shows the pods found before you save.

## 4. Add or remove a pod

Change `replicaCount` in the values file (`values-dp.yaml` for a decoupled
cluster) and run the same command with `helm upgrade` instead of
`helm install`. There is nothing to do in the dashboard: the pod appears in
the cluster, or leaves it, within a minute of its start or its end.

A pod that is starting may read as unreachable, and the cluster as degraded,
until it answers.

## What these files change in the chart

| Setting | Chart's default | Here |
|---|---|---|
| Admin API | Answers its own pod only | Answers the dashboard |
| Control API | Answers its own pod only | Answers the dashboard |
| Address of each pod | No Service gives it | A headless Service does |
| Interface built in APISIX | On | Off: it bypasses teams and roles |

## Good to know

- HTTPS certificates are added in the dashboard, and renewed there by hand.
- Keep one replica of the dashboard: each would supervise every pod.
- All the dashboard knows is in the volume of its etcd, admin keys included:
  back it up.
- A cluster with no pod left is critical, and the dashboard says that the DNS
  name of its nodes does not exist: Kubernetes drops the name with the last pod.
- **Test connection** on an upstream refuses private addresses, those of pods
  and Services among them. Test through a route instead.
- A dashboard outside Kubernetes can configure APISIX if you expose the Admin
  API to it, but can only supervise the pods if it reaches their addresses.

## Remove everything

This deletes the data too: users, instances, routes.

```sh
kubectl delete namespace apisix apisix-dashboard
```
