import { describe, expect, it } from 'vitest';
import { fixedWindowTokens, formatClock, formatMs, limitsForModel, parseWindow, showsBlocked } from './rateLimit';
import type { Bucket, RunSnapshot, Subscription } from './api';

describe('parseWindow', () => {
  it('parses single and compound units', () => {
    expect(parseWindow('30s')).toBe(30);
    expect(parseWindow('1m')).toBe(60);
    expect(parseWindow('1h30m')).toBe(5400);
    expect(parseWindow('1d')).toBe(86400);
  });

  it('returns 0 for invalid windows', () => {
    expect(parseWindow('')).toBe(0);
    expect(parseWindow('1x')).toBe(0);
    expect(parseWindow('m1')).toBe(0);
  });
});

describe('limitsForModel', () => {
  const subs: Subscription[] = [
    {
      subscription_id_header: 'small',
      subscription_description: '',
      priority: 10,
      model_refs: [
        {
          name: 'qwen3-0-6b',
          model_name: 'publishers/maas-demo/models/qwen3-0-6b',
          source: 'internal',
          token_rate_limits: [{ limit: 1000, window: '1m' }],
        },
      ],
    },
    { subscription_id_header: 'none', subscription_description: '', priority: 1, model_refs: null },
  ];

  it('matches by full id or short name', () => {
    expect(limitsForModel(subs, 'publishers/maas-demo/models/qwen3-0-6b')).toEqual([
      { subscription: 'small', limit: 1000, window: '1m', windowSec: 60 },
    ]);
    expect(limitsForModel(subs, 'qwen3-0-6b')).toHaveLength(1);
  });

  it('returns nothing for other models', () => {
    expect(limitsForModel(subs, 'publishers/x/models/other')).toEqual([]);
  });
});

describe('fixedWindowTokens', () => {
  const b = (tokens: number, ok = 0, rateLimited = 0): Bucket => ({ t: 0, ok, rate_limited: rateLimited, errors: 0, blocked: 0, tokens });

  it('accumulates everything without a window', () => {
    expect(fixedWindowTokens([b(1), b(2), b(3)], 0)).toEqual([1, 3, 6]);
  });

  it('keeps counting while the phase is unknown', () => {
    expect(fixedWindowTokens([b(5, 1), b(0, 0, 1), b(0, 0, 1)], 2)).toEqual([5, 5, 5]);
  });

  it('infers the reset from success after 429s, then resets every window', () => {
    // t0 ok, t1-t2 429, t3 ok again (reset), window 2s: next resets at t5, t7
    const tl = [b(10, 1), b(0, 0, 1), b(0, 0, 1), b(4, 1), b(3, 1), b(2, 1), b(0, 0, 1), b(6, 1)];
    expect(fixedWindowTokens(tl, 2)).toEqual([10, 10, 10, 4, 7, 2, 2, 6]);
  });

  it('does not infer a reset from a bucket that still has 429s', () => {
    expect(fixedWindowTokens([b(5, 1), b(0, 0, 1), b(3, 1, 1)], 60)).toEqual([5, 5, 8]);
  });
});

describe('formatting', () => {
  it('formats clock and latency', () => {
    expect(formatClock(75.9)).toBe('1:15');
    expect(formatMs(0)).toBe('-');
    expect(formatMs(250.4)).toBe('250 ms');
    expect(formatMs(1500)).toBe('1.50 s');
  });
});

describe('showsBlocked', () => {
  const snap = (target: 'maas' | 'nemo', blocked: number) => ({ target, summary: { blocked } }) as unknown as RunSnapshot;

  it('shows the blocked outcome for NeMo runs and for any run with blocked requests', () => {
    expect(showsBlocked(snap('nemo', 0))).toBe(true);
    expect(showsBlocked(snap('maas', 2))).toBe(true);
    expect(showsBlocked(snap('maas', 0))).toBe(false);
    expect(showsBlocked(null)).toBe(false);
  });
});
