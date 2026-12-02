# MaaS Client

The MaaS Client plugin lets you exercise **Models-as-a-Service (MaaS)** on Red Hat OpenShift AI from the OpenShift console: send concurrent streaming requests to a model and watch its token rate limit, and see your subscriptions and API keys.

## Pages

| Page | What it shows |
|------|---------------|
| **Console** | The rate limit console: concurrent streaming requests to a MaaS model (directly or through NeMo Guardrails), with live charts of successes, HTTP 429s and token use against the subscription's limit. |
| **Subscription** | The MaaS subscriptions available to you, the models and token rate limits each one includes, and the **API keys you own** for each subscription. |
| **Help** | This page. |

## Rate limit console

Each MaaS subscription limits how many tokens its API keys may use per window (for example `1000 tokens / 1m`). The console makes that limit visible.

1. Pick a **target**:
   - **MaaS gateway**: requests go straight to `/v1/chat/completions` on the MaaS gateway. Paste an **API key**; the key's subscription decides which limit applies. Leave it empty to use your OpenShift token.
   - **NeMo Guardrails**: requests go to a NeMo Guardrails route, which authenticates you with your OpenShift token and calls MaaS with its own API key (and so its own subscription).
2. Choose the **model**, a **prompt**, the number of **concurrent streams**, the **duration** and **max tokens** per reply.
3. Press **Start**. Every stream sends requests back to back until the duration ends or you press **Stop**. After a 429 a stream waits for `retry-after` (1 s if absent) before trying again.

What you see:

| Panel | Shows |
|-------|-------|
| Summary tiles | Succeeded out of requests sent, **rate limited (429)**, errors, blocked by guardrails (NeMo runs only), tokens used, time to first token. The bar below compares tokens counted in the current window with the subscription's limit. |
| Timeline | Left: requests finished each second, split into OK, 429, error and (on NeMo runs) blocked by guardrails. Right: tokens counted in the current rate-limit window, with the limit as a dashed line. Requests turn red once the line reaches the limit; the line drops back to zero when the window resets and requests turn green again. |
| Streams | One row per stream: its state, a strip with one square per recent request (green OK, red 429, orange error, purple blocked by guardrails) and the reply it is streaming, or else its last reply. |
| Rate-limited and failed requests | The latest 50 requests that did not succeed, with their HTTP status, any `retry-after` / `x-ratelimit-*` headers and the response body. |

Notes:

- The streams run in the plugin's backend pod, not in your browser, so many streams can run at once. Leaving the page stops the run; reloading the page reattaches to it.
- MaaS counts tokens from each reply's `usage`. Tokens from replies that sent no usage (NeMo may not) are estimated at about 4 characters per token and marked *est.*
- Requests to NeMo are not streamed (NeMo refuses streaming when output rails are on), so their TTFT is the time to the whole reply.
- NeMo reports every failure, a MaaS 429 among them, as *Internal server error*, even on HTTP 200. The console marks these errors; the NeMo pod logs tell which it was.
- A request NeMo Guardrails refuses (a rail such as `llama guard check input` stopped it) also returns HTTP 200, with a refusal as the reply. The console asks NeMo which rails ran and shows these as *Blocked by guardrails* (purple), with the rail in *Live output*. They are paced (one every 250 ms per stream) rather than backed off. A request blocked on input never reaches the main model, so it counts no tokens; a guard model served through MaaS does use some, which NeMo doesn't report. After an output-rail block the estimate counts the refusal, not the answer it replaced, so it undercounts. If the NeMo server doesn't accept the rails request, blocked requests show as OK.
- MaaS checks the limit when a request arrives and counts its tokens when it finishes, so requests already admitted can push usage past the limit.
- MaaS uses fixed windows that may have started before your run. The console learns the window's timing the first time requests succeed again after 429s; until then the line is the running total.

## Subscriptions

A **MaaSSubscription** grants a set of users or groups access to one or more models, with a priority and per-model token rate limits (for example, `1000 tokens / 1m`). Subscriptions are created by platform administrators as `MaaSSubscription` resources.

The Subscription page lists only the subscriptions **you** can use. This is the same list the MaaS API returns for your identity.

## API keys

Every API key is bound to one subscription. Expand a subscription row to see each key's name, status, creation and expiry dates, and when it was last used.

- By default, only **active** keys are shown.
- Turn on **Show revoked/expired keys** to include revoked keys and keys past their expiry date.
- Keys bound to a subscription you can no longer see are grouped under **Other**.

Key secrets are never shown. They are only displayed once, when the key is created.

### Creating an API key

Create keys from the Models-as-a-Service section of the OpenShift AI dashboard. New keys appear on the Subscription page after a refresh.

## How it works

The plugin's backend forwards your console session token to the MaaS gateway, which authenticates you and returns only your own data:

- `GET /maas-api/v1/subscriptions`
- `POST /maas-api/v1/api-keys/search`

For the rate limit console, the backend sends the streams to `POST /v1/chat/completions` on the MaaS gateway (with your API key) or on the NeMo Guardrails route (with your token), and keeps the results in memory for 10 minutes after the run ends.

The plugin stores nothing on disk, and never stores API keys.
