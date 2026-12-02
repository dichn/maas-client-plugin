import * as React from 'react';
import { Card, CardBody, CardHeader, CardTitle, Label } from '@patternfly/react-core';
import { InnerScrollContainer, OuterScrollContainer, Table, Tbody, Td, Th, Thead, Tr } from '@patternfly/react-table';
import { Outcome, StreamState, StreamStateName } from '../../utils/api';
import { OUTCOME_LABEL, formatMs } from '../../utils/rateLimit';

const STATE_LABEL: Record<StreamStateName, { text: string; color: 'blue' | 'red' | 'grey' }> = {
  idle: { text: 'Idle', color: 'grey' },
  streaming: { text: 'Streaming', color: 'blue' },
  waiting: { text: 'Backing off', color: 'red' },
  done: { text: 'Done', color: 'grey' },
};

const CELL_CLASS: Record<Outcome, string> = {
  ok: 'maas-client__cell--ok',
  rate_limited: 'maas-client__cell--429',
  error: 'maas-client__cell--err',
  blocked: 'maas-client__cell--blocked',
};

// "Blocked" only happens behind NeMo Guardrails, so MaaS runs leave it out of the legend.
export const OutcomeLegend: React.FC<{ showBlocked?: boolean }> = ({ showBlocked }) => (
  <span className="maas-client__legend">
    {(Object.keys(CELL_CLASS) as Outcome[]).filter((o) => showBlocked || o !== 'blocked').map((o) => (
      <span key={o} className="maas-client__legend-item">
        <span className={`maas-client__cell ${CELL_CLASS[o]}`} /> {OUTCOME_LABEL[o]}
      </span>
    ))}
  </span>
);

const Strip: React.FC<{ history: Outcome[]; streaming: boolean }> = ({ history, streaming }) => (
  <span className="maas-client__strip">
    {(history || []).map((o, i) => (
      <span key={i} className={`maas-client__cell ${CELL_CLASS[o]}`} title={OUTCOME_LABEL[o]} />
    ))}
    {streaming && <span className="maas-client__cell maas-client__cell--live" title="In flight" />}
  </span>
);

const StreamLanes: React.FC<{ streams: StreamState[]; showBlocked?: boolean }> = ({ streams, showBlocked }) => (
  <Card>
    <CardHeader actions={{ actions: <OutcomeLegend showBlocked={showBlocked} />, hasNoOffset: true }}>
      <CardTitle>Streams</CardTitle>
    </CardHeader>
    <CardBody>
      <OuterScrollContainer className="maas-client__lanes">
        <InnerScrollContainer>
          <Table aria-label="Streams" variant="compact" isStickyHeader>
            <Thead>
              <Tr>
                <Th modifier="fitContent">Stream</Th>
                <Th modifier="fitContent">State</Th>
                <Th modifier="nowrap">Recent requests (oldest → newest)</Th>
                <Th modifier="fitContent">Requests</Th>
                <Th modifier="fitContent">Tokens</Th>
                <Th modifier="fitContent">Last TTFT</Th>
                <Th width={30}>Live output (last reply)</Th>
              </Tr>
            </Thead>
            <Tbody>
              {streams.map((s) => {
                const state = STATE_LABEL[s.state];
                return (
                  <Tr key={s.id}>
                    <Td dataLabel="Stream">#{s.id}</Td>
                    <Td dataLabel="State">
                      <Label isCompact color={state.color}>
                        {state.text}
                      </Label>
                    </Td>
                    <Td dataLabel="Recent requests">
                      <Strip history={s.history} streaming={s.state === 'streaming'} />
                    </Td>
                    <Td dataLabel="Requests">{s.requests}</Td>
                    <Td dataLabel="Tokens">{s.tokens.toLocaleString()}</Td>
                    <Td dataLabel="Last TTFT">{formatMs(s.ttft_ms)}</Td>
                    <Td dataLabel="Live output" modifier="truncate">
                      <span className={s.blocked ? 'maas-client__preview maas-client__preview--blocked' : 'maas-client__preview'}>
                        {s.preview || ' '}
                      </span>
                    </Td>
                  </Tr>
                );
              })}
            </Tbody>
          </Table>
        </InnerScrollContainer>
      </OuterScrollContainer>
    </CardBody>
  </Card>
);

export default StreamLanes;
