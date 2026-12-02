const PLUGIN_NAME = 'maas-client-plugin';
const PROXY_BASE = `/api/proxy/plugin/${PLUGIN_NAME}/backend/api`;

function getCSRFToken(): string {
  const match = document.cookie.match(/(?:^|;\s*)csrf-token=([^;]*)/);
  return match ? match[1] : '';
}

// An API error with its HTTP status (0 if the request never got a response).
export class HttpError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    'X-CSRFToken': getCSRFToken(),
    ...(options?.headers as Record<string, string> | undefined),
  };
  const resp = await fetch(`${PROXY_BASE}${path}`, {
    ...options,
    headers,
  });
  if (!resp.ok) {
    const err = await resp.json().catch(() => ({ error: resp.statusText }));
    throw new HttpError(err.error || resp.statusText, resp.status);
  }
  return resp.json();
}

export interface TokenRateLimit {
  limit: number;
  window: string;
}

export interface ModelRef {
  name: string;
  model_name: string;
  source: string;
  token_rate_limits: TokenRateLimit[] | null;
}

export interface Subscription {
  subscription_id_header: string;
  subscription_description: string;
  priority: number;
  model_refs: ModelRef[] | null;
}

export interface APIKey {
  id: string;
  name: string;
  username: string;
  subscription: string;
  tenant: string;
  creationDate: string;
  expirationDate: string;
  status: string;
  lastUsedAt?: string;
  ephemeral: boolean;
}

export const getSubscriptions = () => request<Subscription[]>('/subscriptions');
export const getApiKeys = () => request<APIKey[]>('/api-keys');

// A key is "active" only if maas-api says so and it has not passed its expiry.
export function isKeyActive(key: APIKey, now: Date = new Date()): boolean {
  if (key.status !== 'active') {
    return false;
  }
  if (key.expirationDate) {
    const exp = new Date(key.expirationDate);
    if (!isNaN(exp.getTime()) && exp <= now) {
      return false;
    }
  }
  return true;
}

// Group keys by subscription name; keys for unknown subscriptions go under OTHER_GROUP.
export const OTHER_GROUP = '';

export function groupKeysBySubscription(
  keys: APIKey[],
  subscriptionNames: string[],
): Map<string, APIKey[]> {
  const known = new Set(subscriptionNames);
  const groups = new Map<string, APIKey[]>();
  for (const key of keys) {
    const group = known.has(key.subscription) ? key.subscription : OTHER_GROUP;
    if (!groups.has(group)) {
      groups.set(group, []);
    }
    groups.get(group)!.push(key);
  }
  return groups;
}

export function formatRateLimits(limits: TokenRateLimit[] | null | undefined): string {
  if (!limits || limits.length === 0) {
    return 'no limit';
  }
  return limits.map((l) => `${l.limit} tokens / ${l.window}`).join(', ');
}

// ---- Rate-limit console ----

export type Target = 'maas' | 'nemo';
export type Outcome = 'ok' | 'rate_limited' | 'error' | 'blocked';
export type RunState = 'running' | 'draining' | 'finished' | 'stopped';
export type StreamStateName = 'idle' | 'streaming' | 'waiting' | 'done';

export interface Targets {
  maasUrl: string;
  nemoUrl: string;
  appsDomain: string;
  maxStreams: number;
  maxDurationSec: number;
}

export interface RunConfig {
  target: Target;
  url: string; // NeMo route; ignored for MaaS
  apiKey: string; // MaaS API key; empty uses your OpenShift token
  model: string;
  prompt: string;
  maxTokens: number;
  streams: number;
  durationSec: number;
}

export interface RunSummary {
  state: RunState;
  elapsed_sec: number;
  duration_sec: number;
  sent: number;
  in_flight: number;
  ok: number;
  rate_limited: number;
  errors: number;
  blocked: number; // stopped by a NeMo Guardrails rail
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  tokens_estimated: boolean;
  ttft_p50_ms: number;
  ttft_p95_ms: number;
}

export interface Bucket {
  t: number;
  ok: number;
  rate_limited: number;
  errors: number;
  blocked: number;
  tokens: number;
}

export interface StreamState {
  id: number;
  state: StreamStateName;
  requests: number;
  last_status: number;
  tokens: number;
  ttft_ms: number;
  preview: string; // the reply in progress, else the last one ("Blocked by <rail>" when blocked)
  blocked: boolean; // preview names the rail that blocked the last request
  history: Outcome[];
}

export interface RunEvent {
  t: number;
  stream: number;
  outcome: Outcome;
  status: number;
  headers?: Record<string, string>;
  body?: string;
  upstream_limited?: boolean;
}

export interface RunSnapshot {
  id: string;
  target: Target;
  model: string;
  streams: StreamState[];
  summary: RunSummary;
  timeline: Bucket[];
  events: RunEvent[];
}

// Marks a run the backend no longer knows (for example after a plugin pod restart) as stopped.
export const markLost = (s: RunSnapshot): RunSnapshot => ({ ...s, summary: { ...s.summary, state: 'stopped', in_flight: 0 } });

export const isRunActive = (s?: RunSnapshot | null) =>
  !!s && (s.summary.state === 'running' || s.summary.state === 'draining');

export const getTargets = () => request<Targets>('/targets');
export const listModels = (apiKey: string) =>
  request<string[]>('/models', { method: 'POST', body: JSON.stringify({ apiKey }) });
export const startRun = (cfg: RunConfig) =>
  request<RunSnapshot>('/runs', { method: 'POST', body: JSON.stringify(cfg) });
export const getCurrentRun = () => request<RunSnapshot>('/runs/current');
export const getRun = (id: string) => request<RunSnapshot>(`/runs/${encodeURIComponent(id)}`);
export const stopRun = (id: string) =>
  request<RunSnapshot>(`/runs/${encodeURIComponent(id)}`, { method: 'DELETE' });
