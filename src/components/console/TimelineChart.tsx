import * as React from 'react';
import { Card, CardBody, CardTitle, Grid, GridItem } from '@patternfly/react-core';
import {
  Chart,
  ChartAxis,
  ChartBar,
  ChartGroup,
  ChartLine,
  ChartStack,
  ChartThreshold,
  ChartVoronoiContainer,
} from '@patternfly/react-charts/victory';
import { RunSnapshot } from '../../utils/api';
import { ModelLimit, formatClock, fixedWindowTokens, showsBlocked } from '../../utils/rateLimit';

// PF status tokens, so the charts follow the console's light/dark theme.
const COLOR = {
  ok: 'var(--pf-t--global--color--status--success--default)',
  limited: 'var(--pf-t--global--color--status--danger--default)',
  error: 'var(--pf-t--global--color--status--warning--default)',
  blocked: 'var(--pf-t--global--color--nonstatus--purple--400)',
  tokens: 'var(--pf-t--global--color--brand--default)',
};

const HEIGHT = 220;
const PADDING = { top: 20, bottom: 60, left: 55, right: 20 };

// Compact axis labels (1.2k, 1M) so large token limits fit the axis.
const compact = new Intl.NumberFormat(undefined, { notation: 'compact', maximumFractionDigits: 1 });

function useWidth(): [React.RefObject<HTMLDivElement>, number] {
  const ref = React.useRef<HTMLDivElement>(null);
  const [width, setWidth] = React.useState(0);
  React.useEffect(() => {
    if (!ref.current) {
      return undefined;
    }
    const ro = new ResizeObserver(([entry]) => setWidth(Math.floor(entry.contentRect.width)));
    ro.observe(ref.current);
    return () => ro.disconnect();
  }, []);
  return [ref, width];
}

const TimelineChart: React.FC<{ snapshot: RunSnapshot | null; limit?: ModelLimit }> = ({ snapshot, limit }) => {
  const [reqRef, reqWidth] = useWidth();
  const [tokRef, tokWidth] = useWidth();
  const timeline = snapshot?.timeline || [];
  const span = Math.max(10, Math.ceil(snapshot?.summary.duration_sec ?? 60), timeline.length);
  const windowed = fixedWindowTokens(timeline, limit?.windowSec ?? 0);

  const blocked = showsBlocked(snapshot);
  const bars = (key: 'ok' | 'rate_limited' | 'errors' | 'blocked', name: string) =>
    timeline.map((b) => ({ x: b.t, y: b[key], name }));
  const barWidth = Math.max(1, ((reqWidth - PADDING.left - PADDING.right) / span) * 0.8);
  const maxTokens = Math.max(limit?.limit ?? 0, ...windowed, 10);
  const xAxis = <ChartAxis tickFormat={(t: number) => formatClock(t)} tickCount={6} />;

  return (
    <Card>
      <CardTitle>Timeline</CardTitle>
      <CardBody>
        <Grid hasGutter lg={6}>
          <GridItem>
            <div className="maas-client__chart-title">Requests finished per second</div>
            <div ref={reqRef} style={{ height: HEIGHT }}>
              {reqWidth > 0 && (
                <Chart
                  ariaTitle="Requests finished per second"
                  height={HEIGHT}
                  width={reqWidth}
                  padding={PADDING}
                  domain={{ x: [0, span] }}
                  domainPadding={{ x: [barWidth, barWidth] }}
                  legendPosition="bottom"
                  legendData={[
                    { name: 'OK', symbol: { fill: COLOR.ok } },
                    { name: '429 rate limited', symbol: { fill: COLOR.limited } },
                    { name: 'Error', symbol: { fill: COLOR.error } },
                    ...(blocked ? [{ name: 'Blocked by guardrails', symbol: { fill: COLOR.blocked } }] : []),
                  ]}
                  containerComponent={
                    <ChartVoronoiContainer
                      labels={({ datum }) => (datum.y ? `${formatClock(datum.x)} ${datum.name}: ${datum.y}` : null)}
                      constrainToVisibleArea
                    />
                  }
                >
                  {xAxis}
                  <ChartAxis dependentAxis showGrid tickFormat={(t: number) => (Number.isInteger(t) ? t : '')} />
                  <ChartStack>
                    <ChartBar data={bars('ok', 'OK')} barWidth={barWidth} style={{ data: { fill: COLOR.ok } }} />
                    <ChartBar data={bars('rate_limited', '429')} barWidth={barWidth} style={{ data: { fill: COLOR.limited } }} />
                    <ChartBar data={bars('errors', 'Error')} barWidth={barWidth} style={{ data: { fill: COLOR.error } }} />
                    {blocked && <ChartBar data={bars('blocked', 'Blocked')} barWidth={barWidth} style={{ data: { fill: COLOR.blocked } }} />}
                  </ChartStack>
                </Chart>
              )}
            </div>
          </GridItem>
          <GridItem>
            <div className="maas-client__chart-title">
              {limit
                ? `Tokens counted in the current ${limit.window} window vs. the ${limit.limit.toLocaleString()}-token limit`
                : 'Tokens used since the start of the run'}
            </div>
            <div ref={tokRef} style={{ height: HEIGHT }}>
              {tokWidth > 0 && (
                <Chart
                  ariaTitle="Tokens counted in the rate-limit window"
                  height={HEIGHT}
                  width={tokWidth}
                  padding={PADDING}
                  domain={{ x: [0, span], y: [0, maxTokens * 1.1] }}
                  legendPosition="bottom"
                  legendData={[
                    { name: limit ? `Tokens in window` : 'Tokens', symbol: { fill: COLOR.tokens } },
                    ...(limit ? [{ name: 'Subscription limit', symbol: { fill: COLOR.limited } }] : []),
                  ]}
                  containerComponent={
                    <ChartVoronoiContainer
                      labels={({ datum }) => `${formatClock(datum.x)} ${datum.name}: ${Math.round(datum.y).toLocaleString()}`}
                      constrainToVisibleArea
                    />
                  }
                >
                  {xAxis}
                  <ChartAxis dependentAxis showGrid tickFormat={(t: number) => compact.format(t)} />
                  <ChartGroup>
                    <ChartLine
                      data={windowed.map((y, x) => ({ x, y, name: 'Tokens' }))}
                      style={{ data: { stroke: COLOR.tokens, strokeWidth: 2 } }}
                    />
                    {limit && (
                      <ChartThreshold
                        data={[
                          { x: 0, y: limit.limit, name: 'Limit' },
                          { x: span, y: limit.limit, name: 'Limit' },
                        ]}
                        style={{ data: { stroke: COLOR.limited, strokeDasharray: '6,4', strokeWidth: 2 } }}
                      />
                    )}
                  </ChartGroup>
                </Chart>
              )}
            </div>
          </GridItem>
        </Grid>
      </CardBody>
    </Card>
  );
};

export default TimelineChart;
