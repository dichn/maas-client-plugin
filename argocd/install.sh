#!/usr/bin/env bash
# Hand the plugin install to Argo CD: label the namespace for OpenShift GitOps,
# copy the ingress CA, apply the Application, and retire any Helm release.
set -euo pipefail
source "$(dirname "$0")/env.sh"

url=$(maas_url)
nemo=$(nemo_url)

log "Labeling namespace ${NS} for ${ARGOCD_NS}"
oc get namespace "${NS}" >/dev/null 2>&1 || oc create namespace "${NS}"
oc label namespace "${NS}" "argocd.argoproj.io/managed-by=${ARGOCD_NS}" --overwrite

# The ingress CA signs the MaaS gateway certificate; the backend trusts it via this ConfigMap.
log "Copying ingress CA into ConfigMap ${NS}/${CA_CONFIGMAP}"
ca=$(mktemp)
trap 'rm -f "$ca"' EXIT
oc get configmap default-ingress-cert -n openshift-config-managed -o jsonpath='{.data.ca-bundle\.crt}' > "$ca"
[[ -s "$ca" ]] || { echo "ERROR: openshift-config-managed/default-ingress-cert has no ca-bundle.crt" >&2; exit 1; }
oc create configmap "${CA_CONFIGMAP}" -n "${NS}" --from-file=ca-bundle.crt="$ca" \
  --dry-run=client -o yaml | oc apply -f -

log "Applying Application ${APP} (maas.url=${url}, nemo.url=${nemo:-none})"
sed -e "s|\${MAAS_URL}|${url}|" -e "s|\${NEMO_URL}|${nemo}|" "${ARGOCD_DIR}/application.yaml" | oc apply -f -

rc=0
"${ARGOCD_DIR}/verify.sh" || rc=$?

# Once Argo CD owns the resources, drop Helm's release record so helm stops claiming
# them. Kept if the sync failed, so helm rollback/uninstall still work.
if oc get secret -n "${NS}" -l "owner=helm,name=${APP}" -o name | grep -q .; then
  status=$(oc get applications.argoproj.io "${APP}" -n "${ARGOCD_NS}" \
    -o jsonpath='{.status.sync.status}/{.status.health.status}')
  if [[ "$status" == "Synced/Healthy" ]]; then
    log "Removing Helm release record ${APP}"
    oc delete secret -n "${NS}" -l "owner=helm,name=${APP}"
  else
    echo "Keeping Helm release record ${APP}: Application is ${status:-unknown}" >&2
  fi
fi
exit $rc
