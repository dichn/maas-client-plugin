import * as React from 'react';
import { Helmet } from 'react-helmet';
import {
  Alert,
  AlertActionCloseButton,
  Button,
  Card,
  CardBody,
  CardExpandableContent,
  CardHeader,
  CardTitle,
  Flex,
  FlexItem,
  Label,
  PageSection,
  Stack,
  StackItem,
  Title,
  Toolbar,
  ToolbarContent,
  ToolbarItem,
} from '@patternfly/react-core';
import { PlayIcon, StopIcon, UndoIcon } from '@patternfly/react-icons';
import { RunConfig, RunState, Subscription, Targets, getSubscriptions, getTargets, listModels } from '../utils/api';
import { formatClock, limitsForModel, showsBlocked } from '../utils/rateLimit';
import { useRun } from '../utils/useRun';
import RunConfigForm from './console/RunConfigForm';
import SummaryTiles from './console/SummaryTiles';
import TimelineChart from './console/TimelineChart';
import StreamLanes from './console/StreamLanes';
import EventsTable from './console/EventsTable';
import './styles.css';

const STORAGE_KEY = 'maas-client-plugin/console-config';

const DEFAULT_CONFIG: RunConfig = {
  target: 'maas',
  url: '',
  apiKey: '',
  model: '',
  prompt: 'Write a 300-word story about a robot that learns to paint.',
  maxTokens: 256,
  streams: 10,
  durationSec: 120,
};

// Everything but the API key is remembered between visits.
function loadConfig(): RunConfig {
  try {
    const saved = JSON.parse(localStorage.getItem(STORAGE_KEY) || '{}');
    return { ...DEFAULT_CONFIG, ...saved, apiKey: '' };
  } catch {
    return DEFAULT_CONFIG;
  }
}

const STATE_LABEL: Record<RunState, { text: string; color: 'blue' | 'green' | 'grey' | 'orange' }> = {
  running: { text: 'Running', color: 'blue' },
  draining: { text: 'Finishing in-flight requests', color: 'orange' },
  finished: { text: 'Finished', color: 'green' },
  stopped: { text: 'Stopped', color: 'grey' },
};

const ConsolePage: React.FC = () => {
  const [config, setConfig] = React.useState<RunConfig>(loadConfig);
  const [targets, setTargets] = React.useState<Targets | null>(null);
  const [subscriptions, setSubscriptions] = React.useState<Subscription[]>([]);
  const [models, setModels] = React.useState<string[]>([]);
  const [modelsLoading, setModelsLoading] = React.useState(false);
  const [modelsError, setModelsError] = React.useState<string | null>(null);
  const [limitIndex, setLimitIndex] = React.useState(0);
  const [formExpanded, setFormExpanded] = React.useState(true);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const { snapshot, error, busy, active, start, stop, reset, clearError } = useRun();

  React.useEffect(() => {
    const { apiKey, ...rest } = config;
    localStorage.setItem(STORAGE_KEY, JSON.stringify(rest));
  }, [config]);

  // Only the latest model request may update the list: a slow reply for an
  // earlier key must not overwrite the list for the current one.
  const modelsRequest = React.useRef(0);
  const loadModels = React.useCallback(async () => {
    const seq = ++modelsRequest.current;
    setModelsLoading(true);
    setModelsError(null);
    try {
      const ids = await listModels(config.apiKey);
      if (seq !== modelsRequest.current) {
        return;
      }
      setModels(ids);
      // Never keep a hidden model the current key can't call (NeMo models are typed freely).
      setConfig((c) => (c.target !== 'maas' || ids.includes(c.model) ? c : { ...c, model: ids[0] ?? '' }));
    } catch (e) {
      if (seq !== modelsRequest.current) {
        return;
      }
      setModels([]);
      setModelsError(e instanceof Error ? e.message : String(e));
    } finally {
      if (seq === modelsRequest.current) {
        setModelsLoading(false);
      }
    }
  }, [config.apiKey]);

  React.useEffect(() => {
    getTargets()
      .then(setTargets)
      .catch((e) => setLoadError(e instanceof Error ? e.message : String(e)));
    getSubscriptions()
      .then(setSubscriptions)
      .catch(() => setSubscriptions([]));
    loadModels();
    // Load once on mount; later model reloads are triggered from the form.
  }, []);

  const limits = React.useMemo(() => limitsForModel(subscriptions, config.model), [subscriptions, config.model]);
  const limit = limits.length ? limits[Math.min(limitIndex, limits.length - 1)] : undefined;
  const onChange = (patch: Partial<RunConfig>) => {
    if (patch.model !== undefined) {
      setLimitIndex(0);
    }
    setConfig((c) => ({ ...c, ...patch }));
  };

  const onStart = async () => {
    if (await start(config)) {
      setFormExpanded(false);
    }
  };

  const state = snapshot ? STATE_LABEL[snapshot.summary.state] : null;
  const canStart = !!config.model.trim() && !!config.prompt.trim() && !busy;

  return (
    <>
      <Helmet>
        <title>MaaS Client - Rate limit console</title>
      </Helmet>
      <PageSection>
        <Flex justifyContent={{ default: 'justifyContentSpaceBetween' }} alignItems={{ default: 'alignItemsFlexStart' }}>
          <FlexItem>
            <Title headingLevel="h1" size="2xl">
              Rate limit console
            </Title>
            <p className="maas-client__subtitle">
              Send concurrent streaming requests to a MaaS model and watch its token rate limit take effect.
            </p>
          </FlexItem>
          <FlexItem>
            <Toolbar>
              <ToolbarContent>
                {snapshot && state && (
                  <ToolbarItem alignSelf="center">
                    <Label color={state.color}>
                      {state.text} · {formatClock(snapshot.summary.elapsed_sec)} / {formatClock(snapshot.summary.duration_sec)}
                    </Label>
                  </ToolbarItem>
                )}
                <ToolbarItem>
                  {active ? (
                    <Button variant="danger" icon={<StopIcon />} onClick={stop} isDisabled={busy}>
                      Stop
                    </Button>
                  ) : (
                    <Button variant="primary" icon={<PlayIcon />} onClick={onStart} isDisabled={!canStart} isLoading={busy}>
                      Start
                    </Button>
                  )}
                </ToolbarItem>
                <ToolbarItem>
                  <Button variant="secondary" icon={<UndoIcon />} onClick={reset} isDisabled={active || !snapshot}>
                    Reset
                  </Button>
                </ToolbarItem>
              </ToolbarContent>
            </Toolbar>
          </FlexItem>
        </Flex>
      </PageSection>

      <PageSection>
        <Stack hasGutter>
          {loadError && (
            <StackItem>
              <Alert variant="danger" isInline title="Failed to load the console configuration">
                {loadError}
              </Alert>
            </StackItem>
          )}
          {error && (
            <StackItem>
              <Alert variant="danger" isInline title="Run request failed" actionClose={<AlertActionCloseButton onClose={clearError} />}>
                {error}
              </Alert>
            </StackItem>
          )}

          <StackItem>
            <Card isExpanded={formExpanded}>
              <CardHeader
                onExpand={() => setFormExpanded((v) => !v)}
                toggleButtonProps={{ id: 'config-toggle', 'aria-label': 'Configuration', 'aria-expanded': formExpanded }}
              >
                <CardTitle>
                  Configuration
                  {!formExpanded && (
                    <span className="maas-client__muted maas-client__config-summary">
                      {config.target === 'maas' ? 'MaaS' : 'NeMo'} · {config.model || 'no model'} · {config.streams} streams ·{' '}
                      {config.durationSec}s · {config.maxTokens} max tokens
                    </span>
                  )}
                </CardTitle>
              </CardHeader>
              <CardExpandableContent>
                <CardBody>
                  <RunConfigForm
                    config={config}
                    onChange={onChange}
                    targets={targets}
                    models={models}
                    modelsLoading={modelsLoading}
                    modelsError={modelsError}
                    onLoadModels={loadModels}
                    limits={limits}
                    limitIndex={limitIndex}
                    onLimitIndex={setLimitIndex}
                    disabled={active}
                  />
                </CardBody>
              </CardExpandableContent>
            </Card>
          </StackItem>

          <StackItem>
            <SummaryTiles snapshot={snapshot} limit={limit} />
          </StackItem>
          <StackItem>
            <TimelineChart snapshot={snapshot} limit={limit} />
          </StackItem>
          {snapshot ? (
            <>
              <StackItem>
                <StreamLanes streams={snapshot.streams || []} showBlocked={showsBlocked(snapshot)} />
              </StackItem>
              <StackItem>
                <EventsTable events={snapshot.events || []} />
              </StackItem>
            </>
          ) : (
            <StackItem>
              <Card>
                <CardBody className="maas-client__muted">
                  Configure the endpoint, model and number of streams, then press <strong>Start</strong>. Each stream sends
                  requests back to back for the whole duration. Once the subscription&apos;s token limit is used up, requests
                  come back as HTTP 429 until the window resets.
                </CardBody>
              </Card>
            </StackItem>
          )}
        </Stack>
      </PageSection>
    </>
  );
};

export default ConsolePage;
