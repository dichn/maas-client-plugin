# Shared settings for the argocd/ scripts.
ARGOCD_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Fixed: these must match application.yaml and the chart defaults.
NS=maas-client
APP=maas-client-plugin
ARGOCD_NS=openshift-gitops
PLUGIN_NAME=maas-client-plugin
CA_CONFIGMAP=maas-client-plugin-ingress-ca

# Overridable via the environment.

# MaaS gateway (RHOAI). MAAS_URL is derived from its listener hostname if unset.
MAAS_GATEWAY_NS="${MAAS_GATEWAY_NS:-openshift-ingress}"
MAAS_GATEWAY_NAME="${MAAS_GATEWAY_NAME:-maas-default-gateway}"

# NeMo Guardrails route offered as the console's default NeMo endpoint (optional).
NEMO_NS="${NEMO_NS:-nemo-guardrails}"
NEMO_ROUTE="${NEMO_ROUTE:-nemo-maas}"

log() { printf '\n==> %s\n' "$*"; }

maas_url() {
  if [[ -n "${MAAS_URL:-}" ]]; then
    echo "${MAAS_URL}"
    return
  fi
  local host
  host=$(oc get gateway "${MAAS_GATEWAY_NAME}" -n "${MAAS_GATEWAY_NS}" \
    -o jsonpath='{.spec.listeners[?(@.protocol=="HTTPS")].hostname}' | awk '{print $1}')
  if [[ -z "$host" ]]; then
    echo "ERROR: could not read the HTTPS hostname of gateway ${MAAS_GATEWAY_NS}/${MAAS_GATEWAY_NAME}; set MAAS_URL" >&2
    return 1
  fi
  echo "https://${host}"
}

# Prints the NeMo Guardrails route URL, or nothing if it is not deployed.
nemo_url() {
  if [[ -n "${NEMO_URL:-}" ]]; then
    echo "${NEMO_URL}"
    return
  fi
  local host
  host=$(oc get route "${NEMO_ROUTE}" -n "${NEMO_NS}" -o jsonpath='{.spec.host}' 2>/dev/null || true)
  [[ -n "$host" ]] && echo "https://${host}"
  return 0
}
