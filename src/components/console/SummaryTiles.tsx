import * as React from 'react';
import { Card, CardBody, CardTitle, Gallery, Progress, ProgressMeasureLocation, ProgressVariant } from '@patternfly/react-core';
import { RunSnapshot } from '../../utils/api';
import { ModelLimit, formatMs, fixedWindowTokens, showsBlocked } from '../../utils/rateLimit';

interface TileProps {
  title: string;
  value: React.ReactNode;
  detail?: React.ReactNode;
  tone?: 'success' | 'danger' | 'warning' | 'blocked';
}

const Tile: React.FC<TileProps> = ({ title, value, detail, tone }) => (
  <Card isCompact isFullHeight className={tone ? `maas-client__tile maas-client__tile--${tone}` : 'maas-client__tile'}>
    <CardTitle className="maas-client__tile-title">{title}</CardTitle>
    <CardBody>
      <div className="maas-client__tile-value">{value}</div>
      {detail && <div className="maas-client__muted">{detail}</div>}
    </CardBody>
  </Card>
);

const pct = (n: number, total: number) => (total > 0 ? `${Math.round((n / total) * 100)}% of finished` : ' ');

const SummaryTiles: React.FC<{ snapshot: RunSnapshot | null; limit?: ModelLimit }> = ({ snapshot, limit }) => {
  const s = snapshot?.summary;
  const blocked = s?.blocked ?? 0;
  const finished = s ? s.ok + s.rate_limited + s.errors + blocked : 0;
  const series = snapshot && limit ? fixedWindowTokens(snapshot.timeline || [], limit.windowSec) : [];
  const inWindow = series.length ? series[series.length - 1] : 0;
  const used = limit ? (inWindow / limit.limit) * 100 : 0;

  return (
    <>
      <Gallery hasGutter minWidths={{ default: '160px' }}>
        <Tile
          title="Succeeded / sent"
          value={
            <>
              {s?.ok ?? 0}
              <span className="maas-client__tile-total"> / {s?.sent ?? 0}</span>
            </>
          }
          detail={s ? [finished > 0 && pct(s.ok, finished), `${s.in_flight} in flight`].filter(Boolean).join(' · ') : ' '}
          tone="success"
        />
        <Tile
          title="Rate limited (429)"
          value={s?.rate_limited ?? 0}
          detail={pct(s?.rate_limited ?? 0, finished)}
          tone={s?.rate_limited ? 'danger' : undefined}
        />
        <Tile title="Errors" value={s?.errors ?? 0} detail={pct(s?.errors ?? 0, finished)} tone={s?.errors ? 'warning' : undefined} />
        {showsBlocked(snapshot) && (
          <Tile title="Blocked by guardrails" value={blocked} detail={pct(blocked, finished)} tone={blocked ? 'blocked' : undefined} />
        )}
        <Tile
          title="Tokens used"
          value={(s?.total_tokens ?? 0).toLocaleString()}
          detail={s ? `${s.prompt_tokens.toLocaleString()} in / ${s.completion_tokens.toLocaleString()} out${s.tokens_estimated ? ' (est.)' : ''}` : ' '}
        />
        <Tile title="TTFT p50 / p95" value={formatMs(s?.ttft_p50_ms ?? 0)} detail={s?.ttft_p95_ms ? `p95 ${formatMs(s.ttft_p95_ms)}` : ' '} />
      </Gallery>
      {limit && (
        <Card isCompact className="maas-client__window-card">
          <CardBody>
            <Progress
              title={`Tokens in the current ${limit.window} window (subscription ${limit.subscription})`}
              value={Math.min(used, 100)}
              label={`${inWindow.toLocaleString()} / ${limit.limit.toLocaleString()} tokens`}
              valueText={`${inWindow} of ${limit.limit} tokens`}
              measureLocation={ProgressMeasureLocation.outside}
              variant={used >= 100 ? ProgressVariant.danger : used >= 80 ? ProgressVariant.warning : undefined}
              helperText={
                used >= 100
                  ? 'Limit reached: MaaS answers 429 until the window resets. Requests already admitted still finish, so usage can overshoot the limit.'
                  : 'Counted from the usage of finished requests. The window reset is inferred when requests succeed again after 429s.'
              }
            />
          </CardBody>
        </Card>
      )}
    </>
  );
};

export default SummaryTiles;
