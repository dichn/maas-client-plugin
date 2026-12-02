import type { Bucket, Outcome, RunSnapshot, Subscription } from './api';

const UNIT_SECONDS: Record<string, number> = { s: 1, m: 60, h: 3600, d: 86400 };

// Parse a MaaS rate-limit window ("30s", "1m", "1h30m") into seconds; 0 if invalid.
export function parseWindow(window: string): number {
  const parts = window.trim().match(/(\d+)\s*([smhd])/g);
  if (!parts || parts.join('') !== window.replace(/\s+/g, '')) {
    return 0;
  }
  return parts.reduce((total, part) => {
    const [, n, unit] = part.match(/(\d+)\s*([smhd])/)!;
    return total + Number(n) * UNIT_SECONDS[unit];
  }, 0);
}

export interface ModelLimit {
  subscription: string;
  limit: number;
  windowSec: number;
  window: string;
}

// Token rate limits that apply to a model id (e.g. "publishers/maas-demo/models/qwen3-0-6b"),
// matched against each subscription's model refs by full id or short name.
export function limitsForModel(subscriptions: Subscription[], model: string): ModelLimit[] {
  const short = model.split('/').pop();
  const out: ModelLimit[] = [];
  for (const sub of subscriptions) {
    for (const ref of sub.model_refs || []) {
      if (ref.model_name !== model && ref.name !== model && ref.name !== short) {
        continue;
      }
      for (const l of ref.token_rate_limits || []) {
        out.push({
          subscription: sub.subscription_id_header,
          limit: l.limit,
          window: l.window,
          windowSec: parseWindow(l.window),
        });
      }
    }
  }
  return out;
}

// Tokens counted in MaaS's current fixed rate-limit window, for each second of
// the timeline. The limiter's window started before the run, so its phase is
// unknown at first: a reset is inferred when requests succeed again after 429s,
// and from then on the window resets every windowSec. Without a limit or
// window it is simply the running total.
export function fixedWindowTokens(timeline: Bucket[], windowSec: number): number[] {
  const out: number[] = [];
  let start = 0;
  let sum = 0;
  let phaseKnown = false;
  let limitedSinceStart = false;
  for (let i = 0; i < timeline.length; i++) {
    const b = timeline[i];
    if (windowSec > 0) {
      if (phaseKnown && i - start >= windowSec) {
        start += windowSec * Math.floor((i - start) / windowSec);
        sum = 0;
        limitedSinceStart = false;
      } else if (b.ok > 0 && limitedSinceStart && b.rate_limited === 0) {
        start = i;
        sum = 0;
        phaseKnown = true;
        limitedSinceStart = false;
      }
    }
    sum += b.tokens;
    if (b.rate_limited > 0) {
      limitedSinceStart = true;
    }
    out.push(sum);
  }
  return out;
}

export function formatClock(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

export function formatMs(ms: number): string {
  if (!ms) {
    return '-';
  }
  return ms >= 1000 ? `${(ms / 1000).toFixed(2)} s` : `${Math.round(ms)} ms`;
}

export const OUTCOME_LABEL: Record<Outcome, string> = {
  ok: 'OK',
  rate_limited: '429 rate limited',
  error: 'Error',
  blocked: 'Blocked by guardrails',
};

// Whether to show the "Blocked by guardrails" outcome: always for NeMo runs, and for
// any run that has blocked requests, so blocked bars never appear without a legend.
export const showsBlocked = (s?: RunSnapshot | null): boolean => !!s && (s.target === 'nemo' || (s.summary.blocked ?? 0) > 0);

export const OUTCOME_COLOR: Record<Outcome, 'green' | 'red' | 'orange' | 'purple'> = {
  ok: 'green',
  rate_limited: 'red',
  error: 'orange',
  blocked: 'purple',
};
