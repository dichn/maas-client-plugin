# Argo CD install

Deploys the plugin with Argo CD instead of `helm`. The Application in `application.yaml` renders `chart/` from this repo's `main` branch into `maas-client` and keeps it in sync, pruning and self-healing as needed.

## Prerequisites

- `oc` logged in as cluster-admin, plus `python3`
- Red Hat OpenShift GitOps installed, with its default Argo CD instance in `openshift-gitops`
- RHOAI with MaaS: gateway `openshift-ingress/maas-default-gateway`

## Run

```bash
./argocd/install.sh
```

It labels `maas-client` with `argocd.argoproj.io/managed-by=openshift-gitops` so the operator gives Argo CD access to the namespace, then copies the ingress CA into ConfigMap `maas-client-plugin-ingress-ca`. Next it applies the Application with `maas.url` taken from the gateway (override with `MAAS_URL=...`) and `nemo.url` from the `nemo-maas` route, if one exists. Finally it runs `verify.sh`: it waits for `Synced`/`Healthy`, then checks the deployment, the console registration and the backend API with your `oc` token. You can also run `./argocd/verify.sh` on its own.

Settings live in `env.sh`. You can override `MAAS_URL`, `NEMO_URL` and the gateway/route names via the environment. The namespace and names are fixed to match `application.yaml`.

If the plugin was installed earlier with Helm, Argo CD adopts the running resources in place. Once the Application is Synced/Healthy, the script deletes the Helm release record. Argo CD deploys the chart's default image, `ghcr.io/dichn/maas-client-plugin:latest`, so a Helm install that used the in-cluster image switches to ghcr.io.

The chart's hook Job (enable the plugin in `console.operator`) runs as an Argo CD PostSync hook on each sync.

## Updates

- Chart or values changes: push to `main`, and Argo CD syncs them automatically.
- New `:latest` image: the manifests don't change, so restart the pod: `oc rollout restart deploy/maas-client-plugin -n maas-client`.

## Uninstall

```bash
./argocd/uninstall.sh
```
