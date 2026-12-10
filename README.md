# MaaS Client Console Plugin

An OpenShift Console Dynamic Plugin for testing **Red Hat OpenShift AI Models-as-a-Service (MaaS)** from inside the OpenShift web console. Its main feature is a rate limit console: concurrent streaming requests to a MaaS model (directly or through NeMo Guardrails) with live charts that show the subscription's token limit taking effect.

![Rate limit console](docs/images/rate-limit-console.png)

It adds a **MaaS Client** section to the admin perspective:

| Page | Route | Description |
|------|-------|-------------|
| Console | `/maas-client/console` | Rate limit console: N concurrent streams for a set duration, with live summary tiles, a timeline of OK / 429 / error requests and tokens vs. the subscription limit, per-stream lanes, and the latest 429 responses with their headers |
| Subscription | `/maas-client/subscriptions` | Your MaaS subscriptions (priority, models, token rate limits) and the names of your API keys for each one. Active keys are shown by default; a toggle reveals revoked or expired keys |
| Help | `/maas-client/help` | Built-in documentation |

## Quick install (Helm)

Uses the prebuilt image `ghcr.io/dichn/maas-client-plugin:latest`. Requires RHOAI MaaS enabled, `oc` logged in as cluster admin, and `helm`.

```bash
# 1. Namespace + ingress CA (trusted for the MaaS gateway certificate)
oc create namespace maas-client
oc get configmap default-ingress-cert -n openshift-config-managed \
  -o jsonpath='{.data.ca-bundle\.crt}' > /tmp/ingress-ca.crt
oc create configmap maas-client-plugin-ingress-ca -n maas-client \
  --from-file=ca-bundle.crt=/tmp/ingress-ca.crt

# 2. Install (nemo.url is optional)
MAAS_HOST=$(oc get gateway maas-default-gateway -n openshift-ingress \
  -o jsonpath='{.spec.listeners[?(@.protocol=="HTTPS")].hostname}')
helm upgrade --install maas-client-plugin ./chart -n maas-client \
  --set maas.url=https://${MAAS_HOST} \
  --set nemo.url=https://<nemo-route-host> \
  --wait

# 3. Verify — then reload the console; "MaaS Client" appears in the admin nav
oc get pods -n maas-client
oc get consoles.operator.openshift.io cluster -o jsonpath='{.spec.plugins}'
```

Uninstall:

```bash
oc patch consoles.operator.openshift.io cluster --type=json -p "[{\"op\":\"remove\",\"path\":\"/spec/plugins/$(
  oc get consoles.operator.openshift.io cluster -o jsonpath='{.spec.plugins}' \
  | tr -d '[]"' | tr ',' '\n' | grep -n '^maas-client-plugin$' | cut -d: -f1 | awk '{print $1-1}')\"}]"
helm uninstall maas-client-plugin -n maas-client
oc delete namespace maas-client
```

To build and deploy your own image, see [Deployment](#deployment).

To let Argo CD manage the install instead, see [argocd/README.md](argocd/README.md).

## Architecture

```
Browser ─▶ OpenShift Console ─▶ ConsolePlugin proxy (UserToken)
                                      │  Bearer <user token>
                                      ▼
                       maas-client-plugin pod (:9443 TLS)
                       ├── static plugin assets (dist/)
                       ├── Go API  /api/subscriptions, /api/api-keys
                       └── load runner  /api/runs (N goroutines per run)
                                      │  user token / MaaS API key
                                      ▼
                  MaaS gateway (https://maas.apps.<domain>)
                  ├── AuthPolicy ─▶ maas-api  /maas-api/v1/subscriptions
                  │                           /maas-api/v1/api-keys/search
                  └── TokenRateLimitPolicy ─▶ /v1/chat/completions  (429 when the limit is used up)
                  NeMo Guardrails route ─▶ MaaS (optional target)
```

For subscriptions and keys, the backend is a thin proxy. It forwards the logged-in user's console token to the MaaS gateway, whose AuthPolicy authenticates the user, so maas-api returns only that user's subscriptions and keys.

For the rate limit console, the browser starts a run and polls its snapshot every 500 ms; the backend runs the streams, so the browser's per-host connection limit does not cap concurrency. The API key is sent in the request body (the console proxy replaces `Authorization` with the user token), used only for that run, and never logged or returned. Runs live in memory, one active run per user; each user sees only their own. The plugin needs no extra RBAC.

### Backend API

| Route | Upstream |
|-------|----------|
| `GET /api/subscriptions` | `GET {MAAS_URL}/maas-api/v1/subscriptions` |
| `GET /api/api-keys` | `POST {MAAS_URL}/maas-api/v1/api-keys/search` (follows pagination) |
| `POST /api/models` | `GET {MAAS_URL}/v1/models` with the API key in the body (or the user token) |
| `GET /api/targets` | — (MaaS and NeMo endpoints, run limits) |
| `POST /api/runs` | Starts a run: `{target, url, apiKey, model, prompt, maxTokens, streams, durationSec}` → snapshot |
| `GET /api/runs/{id}` | Snapshot of a run (`current` = your latest run) |
| `DELETE /api/runs/{id}` | Stops a run |
| `GET /api/health` | — |

### Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `MAAS_URL` | (required) | MaaS gateway base URL |
| `MAAS_CA_FILE` | | PEM bundle trusted for the gateway certificate (the cluster ingress CA) |
| `MAAS_INSECURE_SKIP_VERIFY` | `false` | Dev only: skip TLS verification to the gateway |
| `NEMO_URL` | | Default NeMo Guardrails route for the console (users can enter another route under the cluster apps domain) |
| `MAX_STREAMS` | `100` | Most concurrent streams per run |
| `MAX_TOTAL_STREAMS` | `2 × MAX_STREAMS` | Most concurrent streams across all users' active runs; each run gets its own connection pool |
| `MAX_DURATION` | `10m` | Longest run |
| `PORT` | `9443` | Server port |
| `PLUGIN_DIST_DIR` | `dist` | Path to the frontend assets |
| `TLS_CERT_FILE` / `TLS_KEY_FILE` | | Serving certificate (required unless `DEV_MODE=true`) |

## Development

```bash
yarn install
yarn test && go test ./...
yarn build

# backend against a real cluster
DEV_MODE=true MAAS_URL=https://maas.apps.<domain> MAAS_INSECURE_SKIP_VERIFY=true PLUGIN_DIST_DIR=dist go run ./cmd/backend

# frontend dev server on :9001 (proxies /api to :9443)
yarn start
```

## Deployment

Prerequisites: OpenShift with RHOAI Models-as-a-Service enabled, `oc` logged in as a cluster admin, `helm`, and `podman`.

**1. Build and push the image** to a registry the cluster can pull from:

```bash
make podman-push REPOSITORY=<registry>/<org>/maas-client-plugin TAG=<tag>
```

**2. Trust the MaaS gateway certificate.** The gateway is served by the cluster ingress, so copy the ingress CA into the plugin namespace:

```bash
oc create namespace maas-client
oc get configmap default-ingress-cert -n openshift-config-managed \
  -o jsonpath='{.data.ca-bundle\.crt}' > /tmp/ingress-ca.crt
oc create configmap maas-client-plugin-ingress-ca -n maas-client --from-file=ca-bundle.crt=/tmp/ingress-ca.crt
```

**3. Install the chart.** `maas.url` is the MaaS gateway's HTTPS hostname; `nemo.url` (optional) is a NeMo Guardrails route offered as the console's default NeMo endpoint:

```bash
MAAS_HOST=$(oc get gateway maas-default-gateway -n openshift-ingress \
  -o jsonpath='{.spec.listeners[?(@.protocol=="HTTPS")].hostname}')
helm upgrade --install maas-client-plugin ./chart -n maas-client \
  --set image.repository=<registry>/<org>/maas-client-plugin --set image.tag=<tag> \
  --set maas.url=https://${MAAS_HOST} \
  --set nemo.url=https://<nemo-route-host>   # optional
```

A post-install hook Job adds the plugin to `consoles.operator.openshift.io/cluster` `spec.plugins` (existing plugins are kept). Set `enablePlugin=false` to enable it yourself. Other values (`load.maxStreams`, `load.maxTotalStreams`, `load.maxDuration`, resources) are in [chart/values.yaml](chart/values.yaml).

**4. Check it.** After the console reloads, **MaaS Client** appears in the admin navigation:

```bash
oc get pods -n maas-client
oc port-forward -n maas-client svc/maas-client-plugin 9443:9443 &
curl -sk https://localhost:9443/api/health
curl -sk -H "Authorization: Bearer $(oc whoami -t)" https://localhost:9443/api/subscriptions
```

**Uninstall:** remove `maas-client-plugin` from `spec.plugins` of `consoles.operator.openshift.io/cluster`, then:

```bash
helm uninstall maas-client-plugin -n maas-client
oc delete namespace maas-client
```
