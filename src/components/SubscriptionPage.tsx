import * as React from 'react';
import { Helmet } from 'react-helmet';
import {
  Alert,
  Bullseye,
  Button,
  EmptyState,
  EmptyStateBody,
  Flex,
  FlexItem,
  Label,
  LabelGroup,
  PageSection,
  Spinner,
  Switch,
  Title,
  Toolbar,
  ToolbarContent,
  ToolbarItem,
} from '@patternfly/react-core';
import { SyncAltIcon, KeyIcon } from '@patternfly/react-icons';
import { Table, Thead, Tr, Th, Tbody, Td, ExpandableRowContent } from '@patternfly/react-table';
import {
  APIKey,
  OTHER_GROUP,
  Subscription,
  formatRateLimits,
  getApiKeys,
  getSubscriptions,
  groupKeysBySubscription,
  isKeyActive,
} from '../utils/api';
import './styles.css';

function formatDate(value?: string): string {
  if (!value) {
    return '-';
  }
  const d = new Date(value);
  return isNaN(d.getTime()) ? value : d.toLocaleString();
}

const StatusLabel: React.FC<{ apiKey: APIKey }> = ({ apiKey }) => {
  if (isKeyActive(apiKey)) {
    return <Label color="green">active</Label>;
  }
  if (apiKey.status === 'active') {
    return <Label color="orange">expired</Label>;
  }
  return <Label color="grey">{apiKey.status || 'unknown'}</Label>;
};

const KeyTable: React.FC<{ keys: APIKey[] }> = ({ keys }) => {
  if (keys.length === 0) {
    return <div className="maas-client__muted">No API keys for this subscription.</div>;
  }
  return (
    <Table aria-label="API keys" variant="compact" borders={false}>
      <Thead>
        <Tr>
          <Th>API key name</Th>
          <Th>Status</Th>
          <Th>Created</Th>
          <Th>Expires</Th>
          <Th>Last used</Th>
        </Tr>
      </Thead>
      <Tbody>
        {keys.map((k) => (
          <Tr key={k.id}>
            <Td dataLabel="API key name">
              <KeyIcon className="maas-client__key-icon" /> {k.name}
            </Td>
            <Td dataLabel="Status">
              <StatusLabel apiKey={k} />
            </Td>
            <Td dataLabel="Created">{formatDate(k.creationDate)}</Td>
            <Td dataLabel="Expires">{formatDate(k.expirationDate)}</Td>
            <Td dataLabel="Last used">{formatDate(k.lastUsedAt)}</Td>
          </Tr>
        ))}
      </Tbody>
    </Table>
  );
};

const SubscriptionPage: React.FC = () => {
  const [subscriptions, setSubscriptions] = React.useState<Subscription[]>([]);
  const [keys, setKeys] = React.useState<APIKey[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState<string | null>(null);
  const [showInactive, setShowInactive] = React.useState(false);
  const [expanded, setExpanded] = React.useState<Set<string>>(new Set());

  const fetchData = React.useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [subs, apiKeys] = await Promise.all([getSubscriptions(), getApiKeys()]);
      setSubscriptions(subs);
      setKeys(apiKeys);
      // Expand everything on first load so key names are visible immediately
      setExpanded((prev) =>
        prev.size > 0 ? prev : new Set([...subs.map((s) => s.subscription_id_header), OTHER_GROUP]),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    fetchData();
  }, [fetchData]);

  const visibleKeys = showInactive ? keys : keys.filter((k) => isKeyActive(k));
  const groups = groupKeysBySubscription(
    visibleKeys,
    subscriptions.map((s) => s.subscription_id_header),
  );
  const otherKeys = groups.get(OTHER_GROUP) || [];

  const toggle = (name: string) =>
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(name)) {
        next.delete(name);
      } else {
        next.add(name);
      }
      return next;
    });

  const renderRows = (
    name: string,
    rowIndex: number,
    cells: React.ReactNode[],
    rowKeys: APIKey[],
  ) => {
    const isExpanded = expanded.has(name);
    return (
      <Tbody key={name || 'other'} isExpanded={isExpanded}>
        <Tr>
          <Td expand={{ rowIndex, isExpanded, onToggle: () => toggle(name) }} />
          {cells}
          <Td dataLabel="API keys">
            <LabelGroup numLabels={3}>
              {rowKeys.map((k) => (
                <Label key={k.id} icon={<KeyIcon />} isCompact>
                  {k.name}
                </Label>
              ))}
            </LabelGroup>
            {rowKeys.length === 0 && <span className="maas-client__muted">none</span>}
          </Td>
        </Tr>
        <Tr isExpanded={isExpanded}>
          <Td colSpan={5}>
            <ExpandableRowContent>
              <KeyTable keys={rowKeys} />
            </ExpandableRowContent>
          </Td>
        </Tr>
      </Tbody>
    );
  };

  return (
    <>
      <Helmet>
        <title>MaaS Client - Subscription</title>
      </Helmet>
      <PageSection>
        <Flex justifyContent={{ default: 'justifyContentSpaceBetween' }} alignItems={{ default: 'alignItemsFlexStart' }}>
          <FlexItem>
            <Title headingLevel="h1" size="2xl">
              Subscription
            </Title>
            <p className="maas-client__subtitle">
              Models-as-a-Service subscriptions available to you, and your API keys for each.
            </p>
          </FlexItem>
          <FlexItem>
            <Button variant="secondary" icon={<SyncAltIcon />} onClick={fetchData} isDisabled={loading}>
              Refresh
            </Button>
          </FlexItem>
        </Flex>
      </PageSection>
      <PageSection>
        <Toolbar>
          <ToolbarContent>
            <ToolbarItem>
              <Switch
                id="show-inactive-keys"
                label="Show revoked/expired keys"
                isChecked={showInactive}
                onChange={(_e, checked) => setShowInactive(checked)}
              />
            </ToolbarItem>
          </ToolbarContent>
        </Toolbar>

        {error && (
          <Alert variant="danger" isInline title="Failed to load MaaS data">
            {error}
          </Alert>
        )}

        {loading && subscriptions.length === 0 ? (
          <Bullseye>
            <Spinner size="xl" aria-label="Loading subscriptions" />
          </Bullseye>
        ) : !error && subscriptions.length === 0 && otherKeys.length === 0 ? (
          <EmptyState titleText="No subscriptions" headingLevel="h2">
            <EmptyStateBody>You do not have access to any MaaS subscriptions.</EmptyStateBody>
          </EmptyState>
        ) : (
          <Table aria-label="MaaS subscriptions">
            <Thead>
              <Tr>
                <Th screenReaderText="Expand" />
                <Th>Subscription</Th>
                <Th>Priority</Th>
                <Th>Models</Th>
                <Th>API keys</Th>
              </Tr>
            </Thead>
            {subscriptions.map((sub, i) =>
              renderRows(
                sub.subscription_id_header,
                i,
                [
                  <Td key="name" dataLabel="Subscription">
                    <strong>{sub.subscription_id_header}</strong>
                    {sub.subscription_description && (
                      <div className="maas-client__muted">{sub.subscription_description}</div>
                    )}
                  </Td>,
                  <Td key="priority" dataLabel="Priority">
                    {sub.priority}
                  </Td>,
                  <Td key="models" dataLabel="Models">
                    {(sub.model_refs || []).map((m) => (
                      <div key={m.model_name || m.name}>
                        {m.name}{' '}
                        <span className="maas-client__muted">
                          ({formatRateLimits(m.token_rate_limits)})
                        </span>
                      </div>
                    ))}
                  </Td>,
                ],
                groups.get(sub.subscription_id_header) || [],
              ),
            )}
            {otherKeys.length > 0 &&
              renderRows(
                OTHER_GROUP,
                subscriptions.length,
                [
                  <Td key="name" dataLabel="Subscription">
                    <em>Other</em>
                    <div className="maas-client__muted">Keys for subscriptions you can no longer see</div>
                  </Td>,
                  <Td key="priority" dataLabel="Priority">
                    -
                  </Td>,
                  <Td key="models" dataLabel="Models">
                    -
                  </Td>,
                ],
                otherKeys,
              )}
          </Table>
        )}
      </PageSection>
    </>
  );
};

export default SubscriptionPage;
