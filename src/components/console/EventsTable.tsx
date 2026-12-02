import * as React from 'react';
import { Card, CardBody, CardTitle, EmptyState, EmptyStateBody, Label } from '@patternfly/react-core';
import { CheckCircleIcon } from '@patternfly/react-icons';
import { InnerScrollContainer, OuterScrollContainer, Table, Tbody, Td, Th, Thead, Tr } from '@patternfly/react-table';
import { RunEvent } from '../../utils/api';
import { OUTCOME_COLOR, formatClock } from '../../utils/rateLimit';

const EventsTable: React.FC<{ events: RunEvent[] }> = ({ events }) => (
  <Card>
    <CardTitle>Rate-limited and failed requests</CardTitle>
    <CardBody>
      {events.length === 0 ? (
        <EmptyState titleText="No rate-limited or failed requests yet" headingLevel="h3" icon={CheckCircleIcon} variant="xs">
          <EmptyStateBody>When the subscription's token limit is reached, the 429 responses appear here.</EmptyStateBody>
        </EmptyState>
      ) : (
        <OuterScrollContainer className="maas-client__events">
          <InnerScrollContainer>
            <Table aria-label="Rate-limited and failed requests" variant="compact" isStickyHeader>
              <Thead>
                <Tr>
                  <Th width={10}>Time</Th>
                  <Th width={10}>Stream</Th>
                  <Th width={15}>Result</Th>
                  <Th width={25}>Rate-limit headers</Th>
                  <Th>Response</Th>
                </Tr>
              </Thead>
              <Tbody>
                {events.map((e, i) => (
                  <Tr key={`${e.t}-${e.stream}-${i}`}>
                    <Td dataLabel="Time">{formatClock(e.t)}</Td>
                    <Td dataLabel="Stream">#{e.stream}</Td>
                    <Td dataLabel="Result">
                      <Label isCompact color={OUTCOME_COLOR[e.outcome]}>
                        {e.status ? `HTTP ${e.status}` : e.outcome === 'rate_limited' ? 'Rate limited' : 'Error'}
                      </Label>
                      {e.upstream_limited && <div className="maas-client__muted">NeMo hides the cause: a MaaS 429 behind NeMo or a NeMo error (see the NeMo pod logs)</div>}
                    </Td>
                    <Td dataLabel="Rate-limit headers">
                      {e.headers ? (
                        Object.entries(e.headers).map(([k, v]) => (
                          <div key={k} className="maas-client__mono">
                            {k}: {v}
                          </div>
                        ))
                      ) : (
                        <span className="maas-client__muted">none</span>
                      )}
                    </Td>
                    <Td dataLabel="Response" modifier="breakWord">
                      <span className="maas-client__mono">{e.body || '-'}</span>
                    </Td>
                  </Tr>
                ))}
              </Tbody>
            </Table>
          </InnerScrollContainer>
        </OuterScrollContainer>
      )}
    </CardBody>
  </Card>
);

export default EventsTable;
