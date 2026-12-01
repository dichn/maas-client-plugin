// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest';

const PROXY_BASE = '/api/proxy/plugin/maas-client-plugin/backend/api';

const mockFetch = vi.fn();
vi.stubGlobal('fetch', mockFetch);
document.cookie = 'csrf-token=test-csrf-token';

import {
  APIKey,
  OTHER_GROUP,
  formatRateLimits,
  getApiKeys,
  getSubscriptions,
  HttpError,
  RunSnapshot,
  getRun,
  groupKeysBySubscription,
  isKeyActive,
  isRunActive,
  markLost,
} from './api';

function jsonResponse(data: unknown, status = 200) {
  return Promise.resolve({
    ok: status >= 200 && status < 300,
    status,
    statusText: 'ERR',
    json: () => Promise.resolve(data),
  });
}

const key = (overrides: Partial<APIKey>): APIKey => ({
  id: 'id',
  name: 'k',
  username: 'u',
  subscription: 's1',
  tenant: 't',
  creationDate: '2026-11-30T00:00:00Z',
  expirationDate: '2099-01-01T00:00:00Z',
  status: 'active',
  ephemeral: false,
  ...overrides,
});

describe('api requests', () => {
  beforeEach(() => mockFetch.mockReset());

  it('fetches subscriptions through the console proxy with CSRF header', async () => {
    mockFetch.mockReturnValue(jsonResponse([{ subscription_id_header: 's1' }]));
    const subs = await getSubscriptions();
    expect(subs[0].subscription_id_header).toBe('s1');
    expect(mockFetch).toHaveBeenCalledWith(
      `${PROXY_BASE}/subscriptions`,
      expect.objectContaining({
        headers: expect.objectContaining({ 'X-CSRFToken': 'test-csrf-token' }),
      }),
    );
  });

  it('surfaces backend error messages', async () => {
    mockFetch.mockReturnValue(jsonResponse({ error: 'Forbidden' }, 403));
    await expect(getApiKeys()).rejects.toThrow('Forbidden');
  });
});

describe('isKeyActive', () => {
  const now = new Date('2026-12-01T00:00:00Z');
  it('is true for active, unexpired keys', () => {
    expect(isKeyActive(key({}), now)).toBe(true);
  });
  it('is false for revoked keys', () => {
    expect(isKeyActive(key({ status: 'revoked' }), now)).toBe(false);
  });
  it('is false for active keys past expiry', () => {
    expect(isKeyActive(key({ expirationDate: '2026-11-01T00:00:00Z' }), now)).toBe(false);
  });
});

describe('groupKeysBySubscription', () => {
  it('groups by subscription and collects unknown ones under OTHER_GROUP', () => {
    const groups = groupKeysBySubscription(
      [key({ id: 'a' }), key({ id: 'b', subscription: 'gone' }), key({ id: 'c' })],
      ['s1'],
    );
    expect(groups.get('s1')!.map((k) => k.id)).toEqual(['a', 'c']);
    expect(groups.get(OTHER_GROUP)!.map((k) => k.id)).toEqual(['b']);
  });
});

describe('formatRateLimits', () => {
  it('formats limits', () => {
    expect(formatRateLimits([{ limit: 1000, window: '1m' }])).toBe('1000 tokens / 1m');
    expect(formatRateLimits(null)).toBe('no limit');
  });
});

describe('markLost', () => {
  it('ends a lost run without touching its results', () => {
    const snap = {
      id: 'r1',
      target: 'maas',
      model: 'm',
      streams: [],
      timeline: [],
      events: [],
      summary: { state: 'running', in_flight: 3, ok: 5 },
    } as unknown as RunSnapshot;
    const lost = markLost(snap);
    expect(lost.summary.state).toBe('stopped');
    expect(lost.summary.in_flight).toBe(0);
    expect(lost.summary.ok).toBe(5);
    expect(isRunActive(lost)).toBe(false);
    expect(snap.summary.state).toBe('running');
  });
});

describe('HttpError', () => {
  it('carries the status of a failed request', async () => {
    vi.stubGlobal('fetch', vi.fn(() => jsonResponse({ error: 'run not found' }, 404)));
    const err = await getRun('gone').catch((e) => e);
    expect(err).toBeInstanceOf(HttpError);
    expect(err.status).toBe(404);
    expect(err.message).toBe('run not found');
  });
});
