#!/usr/bin/env bash
# Waits for the Application to sync, then checks the plugin end to end with your token.
set -uo pipefail
source "$(dirname "$0")/env.sh"
fail=0
check() { if "$@"; then echo "PASS: ${desc}"; else echo "FAIL: ${desc}"; fail=1; fi; }

app="applications.argoproj.io/${APP}"
oc get "${app}" -n "${ARGOCD_NS}" -o name >/dev/null || { echo "ERROR: ${ARGOCD_NS}/${APP} not found" >&2; exit 1; }

# Force a refresh so the status below reflects the current spec, not a previous sync.
log "Waiting for Application ${APP} to be Synced and Healthy"
oc annotate "${app}" -n "${ARGOCD_NS}" argocd.argoproj.io/refresh=normal --overwrite >/dev/null
synced=false
for _ in $(seq 1 60); do
  # refresh-annotation/operation-phase/sync/health; the annotation clears once refreshed.
  status=$(oc get "${app}" -n "${ARGOCD_NS}" \
    -o jsonpath='{.metadata.annotations.argocd\.argoproj\.io/refresh}/{.status.operationState.phase}/{.status.sync.status}/{.status.health.status}')
  [[ "$status" =~ ^/(Succeeded)?/Synced/Healthy$ ]] && { synced=true; break; }
  sleep 5
done
desc="Application ${APP} is Synced/Healthy (refresh/operation/sync/health: ${status})"
check $synced

desc="plugin deployment available"
check bash -c "oc wait deploy/${PLUGIN_NAME} -n ${NS} --for=condition=Available --timeout=60s >/dev/null"

desc="plugin enabled in console.operator"
check bash -c "oc get console.operator cluster -o jsonpath='{.spec.plugins}' | grep -q '\"${PLUGIN_NAME}\"'"

port=19444
oc port-forward -n "${NS}" "svc/${PLUGIN_NAME}" "${port}:9443" >/dev/null 2>&1 &
pf=$!
trap 'kill $pf 2>/dev/null' EXIT
for _ in $(seq 1 20); do curl -sk "https://localhost:${port}/api/health" >/dev/null 2>&1 && break; sleep 0.5; done
token=$(oc whoami -t)

desc="/api/health responds ok"
check bash -c "curl -sk https://localhost:${port}/api/health | grep -q '\"ok\"'"

desc="/api/subscriptions returns a JSON list via the MaaS gateway"
check bash -c "curl -skf -H 'Authorization: Bearer ${token}' https://localhost:${port}/api/subscriptions | python3 -c 'import json,sys; assert isinstance(json.load(sys.stdin),list)'"

desc="/api/subscriptions rejects requests without a token"
check bash -c "[[ \$(curl -sk -o /dev/null -w '%{http_code}' https://localhost:${port}/api/subscriptions) == 401 ]]"

echo
echo "Console: $(oc whoami --show-console 2>/dev/null)/maas-client/subscriptions"
exit $fail
