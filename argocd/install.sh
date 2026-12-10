#!/usr/bin/env bash
# Hand the plugin install to Argo CD: label the namespace for OpenShift GitOps,
# copy the ingress CA, apply the Application, and retire any Helm release.
set -euo pipefail
dir="$(cd "$(dirname "$0")" && pwd)"
source "${dir}/../install/env.sh"

url=$(maas_url)
nemo=$(nemo_url)

log "Labeling namespace ${NS} for openshift-gitops"
oc get namespace "${NS}" >/dev/null 2>&1 || oc create namespace "${NS}"
oc label namespace "${NS}" argocd.argoproj.io/managed-by=openshift-gitops --overwrite

"${INSTALL_DIR}/01-ingress-ca.sh"

log "Applying Application ${RELEASE} (maas.url=${url}, nemo.url=${nemo:-none})"
sed -e "s|\${MAAS_URL}|${url}|" -e "s|\${NEMO_URL}|${nemo}|" "${dir}/application.yaml" | oc apply -f -

# Argo CD now owns the resources; drop Helm's release record so helm stops claiming them.
if oc get secret -n "${NS}" -l "owner=helm,name=${RELEASE}" -o name | grep -q .; then
  log "Removing Helm release record ${RELEASE}"
  oc delete secret -n "${NS}" -l "owner=helm,name=${RELEASE}"
fi

log "Waiting for Application to be Synced and Healthy"
for _ in $(seq 1 60); do
  status=$(oc get application "${RELEASE}" -n openshift-gitops \
    -o jsonpath='{.status.sync.status}/{.status.health.status}')
  [[ "$status" == "Synced/Healthy" ]] && break
  sleep 5
done
echo "Application status: ${status}"
[[ "$status" == "Synced/Healthy" ]] || exit 1

"${INSTALL_DIR}/04-verify.sh"
