#!/usr/bin/env bash
# Remove the Argo CD Application (cascades to the chart resources), the console
# registration and the namespace.
set -euo pipefail
source "$(dirname "$0")/../install/env.sh"

log "Deleting Application ${RELEASE}"
oc delete application "${RELEASE}" -n openshift-gitops --ignore-not-found --wait

log "Disabling console plugin"
plugins=$(oc get console.operator cluster -o json | python3 -c "
import json,sys
p=json.load(sys.stdin)['spec'].get('plugins',[])
print(json.dumps([x for x in p if x!='${PLUGIN_NAME}']))")
oc patch console.operator cluster --type=merge -p "{\"spec\":{\"plugins\":${plugins}}}"

oc delete consoleplugin "${PLUGIN_NAME}" --ignore-not-found
oc delete namespace "${NS}" --ignore-not-found
