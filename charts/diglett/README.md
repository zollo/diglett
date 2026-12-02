# Diglett Helm chart

Deploys [Diglett](https://github.com/zollo/diglett), the web DNS lookup tool and
API, to Kubernetes as a stateless Deployment behind a ClusterIP Service, with a
PodDisruptionBudget and an optional Ingress, ConfigMap-mounted config file, HPA and
Prometheus ServiceMonitor.

Names, labels, the Service, the PodDisruptionBudget and the ServiceMonitor come from
the Zollo Platform's `zollo-app` library chart (zollo/platform `charts/zollo-app`). The
Deployment, Service, HPA and PDB are named `<release>-diglett-web`. From a source
checkout, run `helm dependency build charts/diglett` before `helm lint` or
`helm template`.

## Install

Every Diglett release publishes the chart to GHCR as an OCI artifact, with the
chart version equal to the release version:

```bash
helm install diglett oci://ghcr.io/zollo/charts/diglett --version X.Y.Z \
  --namespace diglett --create-namespace
kubectl port-forward -n diglett svc/diglett-web 8080:80   # then open http://127.0.0.1:8080
```

Omit `--version` for the newest release. If the chart package is still private,
log in first (see [Private packages](#private-packages)). The packaged chart is also attached to
each [GitHub release](https://github.com/zollo/diglett/releases). From a source
checkout, `helm install diglett ./charts/diglett` deploys the `latest` image.

### Private packages

GHCR packages start private. While the chart package is private, log the Helm
client in before installing (a GitHub PAT with `read:packages`); the image pull
secret below does not cover the chart download:

```bash
echo <PAT> | helm registry login ghcr.io -u <github-user> --password-stdin
```

While the `ghcr.io/zollo/diglett` image package is private, also give the
cluster a pull secret:

```bash
kubectl create secret docker-registry ghcr -n diglett \
  --docker-server=ghcr.io --docker-username=<github-user> --docker-password=<PAT>
helm upgrade --install diglett oci://ghcr.io/zollo/charts/diglett -n diglett \
  --set 'imagePullSecrets[0].name=ghcr'
```

## Image tag

A published chart's `appVersion` is the release it was cut from, and `image.tag`
defaults to it, so chart `X.Y.Z` deploys image `X.Y.Z`. A source checkout has no
`appVersion` and uses `latest`. Override `image.tag` with any published
`X.Y.Z`, `X.Y` or `sha-<short>` tag.

## Common values

| Key | Default | Purpose |
| --- | --- | --- |
| `replicaCount` | `1` | Pod count when autoscaling is off. Diglett is stateless, so scaling out is safe. |
| `imagePullSecrets` | `[]` | Pull secrets for a private GHCR package. |
| `service.port` | `80` | The Service is always ClusterIP; the container listens on `containerPort` (`8080`). |
| `ingress.enabled` | `false` | Expose through an Ingress; set `config.trustedProxy: true` alongside it to log the client address the ingress reports. |
| `config.*` | unset | Rendered as `DIGLETT_*` env vars (`timeout`, `concurrency`, `maxHostnames`, `maxResolvers`, `allowCustomResolvers`, `defaultResolvers`, `trustedProxy`). Unset keeps the app default. |
| `configFile` | `{}` | A full Diglett config (see `config.example.yaml`), mounted from a ConfigMap. Use it for a custom resolver list. `config.*` env vars still win over it. |
| `extraEnv` | `[]` | Extra container env vars, e.g. `DIGLETT_RESOLVERS`. |
| `autoscaling.enabled` | `false` | CPU-based HorizontalPodAutoscaler. |
| `podDisruptionBudget.enabled` | `true` | PodDisruptionBudget with `maxUnavailable: 1`, so one replica never blocks a node drain. |
| `metrics.serviceMonitor.enabled` | `false` | Prometheus Operator ServiceMonitor for `/metrics` (`interval`, `labels`). |

See [`values.yaml`](./values.yaml) for everything else (resources, probes,
security contexts, scheduling).

## Test

```bash
helm test diglett -n diglett   # hits /healthz through the Service
```

## Upgrading to 2.x

- The Deployment, Service, HPA and PodDisruptionBudget are renamed `<fullname>-web`, and the
  pod selector gains `app.kubernetes.io/component: web` (a selector can't change in place,
  hence the new name). The Ingress follows. Expect one rollout while the new pods start.
- `service.type` and `service.nodePort` were removed: the Service is always ClusterIP.
  Setting `service.type` to anything else fails the render, and so does
  `service.annotations` (the shared Service template takes none).
- The PodDisruptionBudget is on by default, with `maxUnavailable: 1` instead of
  `minAvailable`.
