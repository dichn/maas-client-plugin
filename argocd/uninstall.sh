#!/usr/bin/env bash
# Remove the Argo CD Application (cascades to the chart resources), the console
# registration and the namespace.
set -euo pipefail
source "$(dirname "$0")/env.sh"

log "Deleting Application ${APP}"
oc delete applications.argoproj.io "${APP}" -n "${ARGOCD_NS}" --ignore-not-found --wait \
  || echo "WARNING: could not delete Application ${APP}; continuing cleanup" >&2

log "Disabling console plugin"
plugins=$(oc get console.operator cluster -o json | PLUGIN_NAME="${PLUGIN_NAME}" python3 -c "
import json,os,sys
p=json.load(sys.stdin)['spec'].get('plugins',[])
print(json.dumps([x for x in p if x!=os.environ['PLUGIN_NAME']]))")
oc patch console.operator cluster --type=merge -p "{\"spec\":{\"plugins\":${plugins}}}"

oc delete consoleplugin "${PLUGIN_NAME}" --ignore-not-found
oc delete namespace "${NS}" --ignore-not-found
