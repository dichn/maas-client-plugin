import * as React from 'react';
import { HttpError, RunConfig, RunSnapshot, getCurrentRun, getRun, isRunActive, markLost, startRun, stopRun } from './api';

const LOST_MESSAGE =
  'The backend no longer has this run, probably because the plugin pod restarted. The results shown are the last ones received.';

const isLost = (e: unknown) => e instanceof HttpError && e.status === 404;

const POLL_MS = 500;

// Starts and stops a backend load run and polls its snapshot while it is active.
// Leaving the page stops an active run so it does not keep sending requests unseen.
export function useRun() {
  const [snapshot, setSnapshot] = React.useState<RunSnapshot | null>(null);
  const [error, setError] = React.useState<string | null>(null);
  const [busy, setBusy] = React.useState(false);
  const active = isRunActive(snapshot);
  const id = snapshot?.id;

  const activeRef = React.useRef<string | null>(null);
  activeRef.current = active && id ? id : null;

  React.useEffect(() => {
    if (!active || !id) {
      return undefined;
    }
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      try {
        const s = await getRun(id);
        if (!cancelled) {
          setSnapshot(s);
          setError(null);
        }
      } catch (e) {
        if (cancelled) {
          return;
        }
        if (isLost(e)) {
          // Stop polling: the run is gone and will never come back.
          setSnapshot((prev) => (prev ? markLost(prev) : prev));
          setError(LOST_MESSAGE);
          return;
        }
        setError(e instanceof Error ? e.message : String(e)); // transient: keep polling
      }
      if (!cancelled) {
        timer = setTimeout(poll, POLL_MS);
      }
    };
    timer = setTimeout(poll, POLL_MS);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [active, id]);

  // Reattach to a run still active from before a page reload.
  React.useEffect(() => {
    getCurrentRun()
      .then((s) => {
        if (isRunActive(s)) {
          setSnapshot((prev) => prev ?? s);
        }
      })
      .catch(() => undefined);
  }, []);

  React.useEffect(
    () => () => {
      if (activeRef.current) {
        stopRun(activeRef.current).catch(() => undefined);
      }
    },
    [],
  );

  // Resolves true if the run started.
  const start = React.useCallback(async (cfg: RunConfig): Promise<boolean> => {
    setBusy(true);
    setError(null);
    try {
      setSnapshot(await startRun(cfg));
      return true;
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      return false;
    } finally {
      setBusy(false);
    }
  }, []);

  const stop = React.useCallback(async () => {
    if (!id) {
      return;
    }
    setBusy(true);
    try {
      setSnapshot(await stopRun(id));
    } catch (e) {
      if (isLost(e)) {
        setSnapshot((prev) => (prev ? markLost(prev) : prev));
        setError(LOST_MESSAGE);
      } else {
        setError(e instanceof Error ? e.message : String(e));
      }
    } finally {
      setBusy(false);
    }
  }, [id]);

  const reset = React.useCallback(() => {
    setSnapshot(null);
    setError(null);
  }, []);

  const clearError = React.useCallback(() => setError(null), []);

  return { snapshot, error, busy, active, start, stop, reset, clearError };
}
