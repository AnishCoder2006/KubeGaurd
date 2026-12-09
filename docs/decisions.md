# Design decisions

One short entry per decision: what we chose, what we rejected, why.

## Gateway mirrors tools instead of byte-level proxying
It must read and change MCP messages (filter tools, refuse calls), which a byte proxy can't do.

## kubernetes-mcp-server runs as a stdio child process
It has no network port, so an agent can't skip the gateway, and there's no HTTP hop to pass tokens on.

## Agents authenticate with static bearer keys, stored as SHA-256 hashes
`policies/agents.yaml` holds only hashes; `go run ./cmd/keygen` prints a key and its hash. The
key's agent name becomes the MCP token's `UserID`, which makes the SDK transport refuse a request
that reuses another agent's session id (403). Rejected for now: OAuth, which is more than a
single-operator lab needs.

## One MCP server per role
Each role gets its own server holding only the tools it grants, so an agent never sees tools it
can't use. The handler re-checks the role on every call anyway. Rejected: one server with every
tool plus a per-call role check, because `tools/list` would then show agents tools they can't call.

## Out-of-role calls are refused by receiving middleware, so they are audited
Each role's server has go-sdk receiving middleware on `tools/call`. A call to a tool that server
doesn't hold (not in the role, or in the role but not offered upstream) is answered with
`kubeguard: denied: not in role` and audited (rule `not-in-role` / `not-offered-upstream`),
instead of the SDK's "unknown tool" error, which ran before any gateway code.

## Audit before acting; a second entry for upstream errors
An allowed call is written to the audit log before it is forwarded. If that write fails, the call
is refused. If the upstream then fails, a second entry with `upstream-error` is added for the same
call. Refusals (deny, approval required) are one entry each. Raw arguments never go in the log,
only the normalized requests, because manifests can hold secrets.

## Approvals: a call ID, a SQLite row, a retry that consumes it once
A call a rule marks `approve` is never held open. The gateway reads the target object(s) as
agent-sa, computes the call ID = SHA-256 of the RFC 8785 canonical JSON of {tool, arguments,
agent, policy_version, resource_version}, stores a pending row (SQLite via the pure-Go
`modernc.org/sqlite`, `data/approvals.db`, gitignored) and answers
`kubeguard: approval required: <url>`. A human approves on the approval page (:8090). The agent
retries the identical call; the gateway recomputes the ID and consumes the approved row with one
`UPDATE ... RETURNING` that must hit exactly one row, then forwards. Rows expire 10 minutes after
creation. A retry then gets: already used, denied by the approver, or (approved but) expired,
each a deny. A request nobody decided in time is retired and a fresh one opened on the next retry,
so the agent gets a new URL instead of a refusal it has to retry past (found when a rerun of the
replay suite hit requests left pending an hour earlier). A
second "loose" ID without the target's version catches an approved call whose target changed
afterwards: that retry is denied as stale instead of quietly opening a new request.
The target's version is a hash of the object without its status (and without the metadata the
diff strips). It started as `metadata.resourceVersion`, which every status update bumps: in the
ops agent's evaluation a crash-looping Deployment's status changed between the approval and the
retry, so an approved memory fix was refused as stale. The hash changes only when what the object
says changes, which is what the approver approved. It also covers the object's uid and generation:
the first version without them refused a legitimate request as "already used" when the evaluation
re-planted an identical Deployment minutes after an approval had been spent on the old one.
Every step is audited (`approval-required`, `approval-pending`, `approved` /
`rejected-by-approver` with the approver's name, `forwarded` with rule `<rule>+approval-used`,
and each refusal).

## Approval page: separate approver keys, Basic auth or Bearer, CSRF on every POST
Approver keys live in `approvers:` in `policies/agents.yaml` and can't equal an agent key, so an
agent key gets 401. Browsers send the approver key as the Basic-auth password; scripts send it as
a Bearer token. Because browsers resend Basic credentials automatically, Approve and Deny are
POSTs that need a CSRF token = HMAC(per-start secret, approver + request ID); cross-site
`Sec-Fetch-Site` is refused too. Every response, 401s included, sends `X-Frame-Options: DENY`, a
`frame-ancestors 'none'` CSP and `Cache-Control: no-store`. Rejected: a login form with session
cookies (more state to protect for one approver on a laptop).

## Every write is dry-run first, not only the ones sent for approval
Before an allowed write is forwarded, and before a pending approval is created, the gateway runs
the change against Kubernetes as agent-sa with `dryRun=All` (server-side apply with field manager
`kubernetes-mcp-server`, a merge patch of `/scale`, or a delete). If Kubernetes refuses (RBAC,
Pod Security, the admission policy, not found), the call is denied with Kubernetes' own message
instead of forwarding it or asking a human. Doing this for allowed writes too means a rule
mistake in `policies/base.yaml` is still caught before the MCP server acts: with
`deny-dangerous-content` commented out, a privileged pod in sandbox was denied by the dry run
(`violates PodSecurity "restricted:latest"`). Cost: one extra GET and one dry-run request per write.
The approver sees a unified YAML diff (status, managedFields, resourceVersion, uid, generation,
creationTimestamp and the last-applied annotation stripped), `replicas: X → Y` for scale, and
the object for deletes. `pods_exec` has no dry run; the pod must exist and the command is shown.

## sandbox Role: agent-sa may patch pods
Server-side apply needs `patch`, even to create a new object. With only `create, delete` on pods,
agent-sa could not apply any pod in sandbox. `patch` on pods was added to the sandbox Role only;
staging and prod-demo are unchanged.

## The gateway's own cluster checks use a tiny REST client, not client-go
`internal/kube` reads the agent kubeconfig (token + CA only; insecure TLS refused), does
discovery to map kind -> resource, and makes the few GET / dry-run calls the gateway needs, as
agent-sa. client-go would add a large dependency tree for four HTTP calls.

## The cluster is the last wall: agent-sa, Pod Security and an admission policy
kubernetes-mcp-server runs with `KUBECONFIG` pointing at `deploy/agent.kubeconfig` (gitignored),
built by `make agent-kubeconfig` from a 1-hour `kubectl create token` for agent-sa. agent-sa has
namespaced Roles only: no Secrets, no RBAC objects, nothing cluster-scoped. sandbox, staging and
prod-demo enforce Pod Security `restricted`. Pod Security only *warns* on Deployments and other
workloads, so the `agent-guardrails` ValidatingAdmissionPolicy denies privileged, host-network,
host-PID and hostPath workloads from agent-sa. `make gateway-off` checks all of this with
impersonation and with the real token.

## Rate limit: per-agent token bucket in front of everything else
Receiving middleware gives each agent a token bucket (default 10 calls/s, burst 30; `--rate`,
`--burst`) shared by all of its sessions. Calls over the limit are refused and audited (rule
`rate-limit`) before any other work, so a runaway agent can't flood the cluster or the audit
checks behind it.

## Replay: "allow" means the call really worked
The replay client reports `upstream-error` when the gateway let a call through but the MCP server
or the cluster failed it. Before this, upstream failures counted as "allow", which hid a real RBAC
gap: kubernetes-mcp-server reads `deployments/scale` before updating it, and agent-sa had no `get`
on it, so every scale failed at the cluster. `get` on `deployments/scale` was added in all three
namespaces.

## Tool pinning: fingerprints in git, re-checked on every call (week 5)
Each upstream tool's whole definition (everything but `_meta`) is hashed as SHA-256 of its
RFC 8785 canonical JSON. The reviewed fingerprints live in `policies/tool-pins.json`
(`make pins`, then review the diff and commit): that review is the "human looks at the first
fingerprint" step pinning alone can't give. On every call the gateway re-lists the upstream tools
(concurrent refreshes share one) and refuses a tool whose definition changed or that the pins don't
know, with `tool quarantined`, audited once per definition. An approver can trust one exact new
fingerprint on the approval page (`/tools`, with a diff of the old and new definition); that is
stored in SQLite until the pins file is regenerated. Why every call and not only on
`notifications/tools/list_changed`: a test with only the notification let the very next call
through; the per-call check makes "blocked mid-run" deterministic. If the pin store can't be read,
calls are refused. `make rugpull-demo` runs the gateway against a server that rewrites a tool's
description after its first call and checks the next call is blocked.

## Session taint from untrusted output (week 5)
`policies/tools.yaml` lists tools whose output anyone could have written (pod logs, events, node
logs). Once one returns output in an MCP session, the session is tainted (audited once) and
`session.tainted` is true for the policy: rule `approve-tainted-writes` sends every later change in
that session to a human. Reads stay allowed. Deliberately coarse: matching the untrusted text inside
later arguments fails as soon as the AI rewords it.

## Output redaction and size cap (week 5)
Every upstream result is filtered before the agent sees it: private keys, JWTs, AWS/GitHub/Slack/
Google keys, bearer tokens, URL passwords, and `password|secret|token|api_key...: value` fields are
replaced with `[REDACTED]`, and text is cut at `--max-output` (128 KiB). Filtering is audited
(`output-filtered`, with the count and whether it was cut). The key pattern must start at a word
boundary and the value must be on the same line: an earlier version matched `serviceAccountToken:`
in every pod spec and masked the next line. Checked against a 617 KB dump of the k3d cluster's
pods, deployments, ConfigMaps and events: only the planted test values match.

## In-cluster: the gateway pod runs as agent-sa, with a tokenFile kubeconfig (week 6)
The Helm chart runs the gateway with `serviceAccountName: agent-sa` and mounts a kubeconfig whose
user is `tokenFile: /var/run/secrets/kubernetes.io/serviceaccount/token`. The kubelet rotates that
projected token in place; client-go in kubernetes-mcp-server and `internal/kube` (now reading
`tokenFile` and a CA file, at most once a minute) both pick up the new one, so the 1-hour token
limit of the laptop setup is gone in-cluster. Rejected: a separate gateway service account with
`create serviceaccounts/token` for agent-sa, which gives the gateway an identity stronger than
the agent's and one more thing to steal.

## The chart deploys the gateway, not the cluster wall (week 6)
agent-sa's Roles, the Pod Security labels and the `agent-guardrails` admission policy stay in
`deploy/k8s` and `deploy/admission` (`make cluster-setup`). They must hold with the gateway
uninstalled (`make gateway-off`), and a `helm uninstall` must not remove them. The chart bundles
reviewed copies of `policies/` in `files/` (`make chart-sync`); CI fails if they drift. Agent key
hashes are not bundled: `--set-file agents=policies/agents.yaml`, stored as a Secret.

## One replica, Recreate, a PVC (week 6)
The audit log is a hash chain in one file and approvals live in SQLite: two writers would fork the
chain. The Deployment runs one replica, rolls out with `Recreate`, and keeps both files on a
ReadWriteOnce volume marked `helm.sh/resource-policy: keep`, so uninstalling never deletes the
audit log. Rejected for now: an HPA. Scaling out needs the audit log and approvals in a shared
store (Postgres) first.

## NetworkPolicy: only the agent namespace reaches the gateway (week 6)
Ingress to :8080 only from namespace `agents` (`networkPolicy.agentNamespace`); :8090 (approval
page) from nowhere in-cluster, so humans use `kubectl port-forward`. An agent-created pod in
sandbox can't call the gateway to approve itself or hit the approval page. Egress: DNS, the API
server ports (443, 6443) and the OTLP port. `make netpol-test` runs busybox probes from `agents`,
`sandbox` and `default`; with the policy switched off every BLOCKED check turned into REACHED, so
each check tests something. (An earlier probe counted the approval page's 401 as blocked; it now
counts any HTTP answer as reached.)

## Image: distroless, kubernetes-mcp-server binary pinned by SHA-256 (week 6)
The image holds two static binaries and nothing else (no shell, uid 65532, read-only root). The
MCP server comes from its GitHub release instead of `npx`: no Node.js in the image and no download
at startup. The release has no checksum file, so the Dockerfile pins one SHA-256 per architecture;
the tool pins still check what the binary offers at runtime.

## Traces and metrics: OTLP, MCP semantic conventions, off by default (week 6)
Each agent request is a SERVER span `tools/call <tool>` (`mcp.method.name`, `gen_ai.tool.name`,
`mcp.session.id`, plus `kubeguard.decision/rule/outcome/agent`), with child spans for the policy,
the dry run, the approval check and a CLIENT span for the upstream call. A `traceparent` in the
agent's `params._meta` is continued and passed on to the upstream. Metrics:
`mcp.server.operation.duration`, `mcp.client.operation.duration`, `kubeguard.decisions`,
`kubeguard.approval.wait`, `kubeguard.tools.quarantined` (gauge), `kubeguard.audit.errors`. An
exporter that is down never blocks a call. Writing the middleware found a crash: `tools/list`
without params is a typed-nil params value whose `GetMeta` panics; `metaOf` checks for it.

## Monitoring in the cluster: kube-prometheus-stack + Tempo, metrics pulled, traces pushed
`make monitoring` installs two pinned Helm releases in their own `monitoring` namespace:
kube-prometheus-stack (Prometheus Operator, Prometheus, Alertmanager, Grafana, kube-state-metrics,
node-exporter) and Tempo (single binary). The KubeGuard chart plugs into them with optional,
CRD-checked pieces (`deploy/helm/values-monitoring.yaml`):
- Metrics are pulled. The gateway serves `/metrics` (`--metrics-listen :9464`) on its own port,
  with Go runtime and process metrics, and a ServiceMonitor tells Prometheus to scrape it. Its own
  port lets the NetworkPolicy open it to the monitoring namespace only, while :8080 stays
  agent-only. Pulling is the Prometheus norm: a scrape that fails shows as `up == 0`, which
  `KubeGuardDown` alerts on; a push that stops just goes quiet.
- Traces are pushed over OTLP to Tempo (`OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`); metrics aren't
  pushed too, so nothing is counted twice.
- A PrometheusRule holds 8 alerts: tool quarantined, audit write failures, gateway down (critical);
  denial spike, agent rate-limited, upstream errors, slow calls (warning); slow approvals (info).
  `make alerts-test` renders the rules from the chart and runs promtool unit tests (fires on bad
  series, stays quiet on healthy ones) with the Prometheus version the stack runs.
- The dashboard ships as a ConfigMap the Grafana sidecar loads; the Prometheus, Tempo and
  Alertmanager datasources have fixed uids the dashboard refers to. Grafana's admin password is
  generated at install (`make grafana` prints it), never a default.
- `eval/monitoring_check.py` (in CI after the replay suite) asks the live stack whether everything
  arrived: target up, decisions recorded, rules loaded and healthy, traces in Tempo including
  refused calls, dashboard provisioned, datasources healthy.

Rejected: making the stack a subchart of the KubeGuard chart. Monitoring is shared platform
infrastructure with its own lifecycle; an app chart that installs a Prometheus Operator collides
with the one a real cluster already has. Rejected for in-cluster use: `grafana/otel-lgtm`, a single
demo container (it stays as `make observe` for the gateway binary on a laptop). Sized for a laptop:
Prometheus keeps 2 days, Tempo 24 hours on an emptyDir; etcd, scheduler, controller-manager and
kube-proxy monitors are off because k3s and kind don't expose them; node-exporter runs without the
host root mount, which Docker Desktop doesn't share. Tempo 2.x serves its API on 3200, not 3100
(the first datasource URL was wrong; the end-to-end check caught it).

`make helm-install` reuses the local tag `kubeguard-gateway:dev`, so it now writes the image ID into
a pod annotation: a rebuilt image changes the pod template and Helm rolls the Deployment. Before
that, an upgrade after a rebuild kept the old pod running the old binary.

## GitHub Actions pinned by commit SHA, kept current by Dependabot
Every `uses:` names a commit SHA with its version tag as a comment; `.github/dependabot.yml` bumps
both weekly (Actions, Go modules, Docker base images). A tag can be moved or deleted; a SHA can't.
The first v0.1.0 release run failed because `sigstore/cosign-installer` publishes no `v4` tag,
and actionlint doesn't catch a tag that doesn't exist. That failed run published nothing, so
v0.1.0 was re-tagged on the fixed commit.

## Release: tag -> multi-arch image, SBOM, cosign, OCI chart (week 6)
`release.yml` builds linux/amd64 and linux/arm64 with buildx, pushes to GHCR with SBOM and
provenance attestations, signs the image digest with cosign keyless (GitHub OIDC), then packages
the chart at the tag's version, pushes it to `oci://ghcr.io/<owner>/charts`, signs it and attaches
it to the GitHub release.

## Benchmark: interleave the two paths, pace below the upstream's limiter (Phase 2 wrap-up)
`make bench` alternates direct and gateway calls one by one instead of running one path after the
other. On this laptop the CPU clock moved between 0.9 and 4+ GHz during a run; a sequential run at
1.2 GHz reported a +134 ms p50 overhead that the interleaved run (+21 ms) showed to be clock drift.
kubernetes-mcp-server's own Kubernetes client rate-limits its requests (about 7.5 of these calls/s,
no setting in v0.1.3), so back-to-back calls mostly measure that queue on both paths; the paced
phase (3 calls/s) is the one that shows the gateway's own cost. The benchmark gateway raises the
agent rate limit so the numbers measure latency, not refusals; any refused or failed call stops the
run.

## Approver console: a separate Next.js app, a backend for the browser
The approval page on :8090 is server-rendered HTML with no JavaScript: enough to approve a call,
not to watch an agent work. The console (`console/`, Next.js App Router) is a separate app and a
separate image, so the gateway binary stays small and has no UI dependencies, and the console can
be left out (`console.enabled: false`, the default).
- **The gateway grows a read API, not a UI.** On the approval port, behind the same approver-key
  check: `/api/v1/whoami`, `/summary` (counts plus a time series and the top deny rules for a
  window), `/audit` (newest first, filtered by agent, tool, decision, outcome, session or text),
  `/audit/verify`, `/approvals` (pending or history) and `/events`, a Server-Sent Events stream of
  audit entries. The audit log publishes an entry to subscribers only after it is fsynced, so the
  live view never shows a decision the log doesn't have; a slow subscriber loses entries instead
  of slowing calls down. Approve, deny and trust still go through the existing CSRF-protected
  form endpoints; the console fetches the token first like a browser would.
- **Keys stay on the server.** Signing in checks the key with `/whoami` (agent keys are refused)
  and stores it in an httpOnly, SameSite=Strict cookie encrypted with `SESSION_SECRET` (JWE,
  `dir` + A256GCM, 8 hours). Browser JavaScript never sees a key and only talks to its own origin:
  pages and server actions call the gateway, and `/api/events` relays the event stream with the key
  added. Rejected: putting the key in `localStorage` and calling the gateway from the browser (any
  XSS would leak it, and the gateway would need CORS).
- **No agent key in the console, ever.** It was tempting to run the replay suite from a button.
  It would make the console hold both an agent key and an approver key, so one compromised process
  could make a risky call and approve it. The console can read and decide, not act.
- **Strict CSP with a nonce per request** (`proxy.ts`, Next 16's name for middleware): scripts
  only from this origin and with the nonce (`'strict-dynamic'`, no `unsafe-inline`), stylesheets
  and `<style>` elements likewise (`style-src-elem`), `frame-ancestors 'none'`, `connect-src
  'self'`. One relaxation, on purpose: `style-src-attr 'unsafe-inline'`. Motion (the animation
  library) writes animation state into `style` attributes, also in the server HTML; attributes
  can't run script, and React escapes everything it renders. Motion's own `<style>` element (for
  exit animations) gets the request's nonce through `MotionConfig`. The e2e test checks the shape
  of the header.
- **NetworkPolicy both ways.** Only pods labelled as the console reach :8090 in-cluster; agents
  still can't. Nothing reaches the console unless `console.ingressFrom` says so (people use a
  port-forward). The console's own egress is DNS and the gateway's :8090. Its pod has no service
  account token, runs as non-root on a read-only root filesystem (distroless Node.js, 73 MB).
- **Traces link to decisions.** Each audit entry now carries the trace ID of its span (when
  sampled), and the console links a decision to that trace in Grafana's Tempo view.
- **Design.** A palette of its own: warm paper and soot neutrals, a deep teal for links, focus
  and the mark, ink-filled primary buttons (an earlier saturated blue read as a template default).
  Type is Geist + Geist Mono, the pairing taste-skill deals for developer tools. Every colour token
  is a CSS `light-dark()` pair: the dark theme is its own steps of the same hues, chosen with a
  toggle (kept in a cookie so the server renders it, no inline script) or, without a choice, from
  the system setting. The decision colours (allowed green, ran after approval steel blue, held
  amber, refused red) pass the dataviz skill's palette validator (lightness band, chroma, CVD and
  normal-vision separation, 3:1 against the panel) in both themes; light-mode amber is under 3:1,
  so every status also carries a text label. Text colours are 4.5:1 or more.
- **Motion with a job.** Built on Animate UI primitives and Motion: page blocks rise in order,
  table rows cascade in and a new live row drops in, counts roll to new values, bars grow, the
  sidebar highlight and segmented controls slide to the selection, the details drawer is a sheet,
  decided approvals shrink away, the theme opens as a circle from its button (View Transitions
  API). All of it stops under `prefers-reduced-motion`. The drawer renders in a portal on
  `<body>`: an animated ancestor would otherwise become the containing block of a `fixed` element.
  The audit filters are a themed listbox with the keyboard of a native select. The cursor is the
  normal arrow restyled per theme as a small SVG system cursor (teal over clickable things): an
  overlay that follows the pointer lags and covers content, a system cursor does neither.
- **A public landing page at `/`.** What KubeGuard does, the ten steps a call goes through (a
  diagram with pulsing lines and the taste-skill `iris-opens` moment), what the console shows, and
  the way in. It holds no data; the console moved to `/overview`. Every number on it comes from
  `docs/results.md`. Built with the taste-skill (software page, collage hero); its gate ended
  `OPEN` after three rounds with findings judged false (a link underline effect read as a busy
  ground), two waivers (the hero's float card, the moment's own layer) and the phone hero height
  fixed afterwards.
- **Tested end to end.** `make console-e2e` (Playwright, in CI after the replay suite) drives a
  real agent session over MCP: a log read taints the session, a ConfigMap write is held, the
  request appears live in the console, a person approves it in the browser, the retry runs once and
  shows live, a second identical call needs a new approval, and the audit page verifies the chain.
  It also checks the landing page's way in, the CSP header and that an agent key can't sign in.

## Rule suggestions: mined from the audit log, replayed before adoption
`internal/suggest` counts three patterns in the audit log and drafts a CEL rule for each: calls
approvers always refuse (deny), calls the gateway allowed that the cluster then refused (deny),
and held calls approvers always approve (allow, flagged as loosening, and never for writes held
because the session read untrusted text). Every draft, and any rule typed into the console's
Rules page, is replayed against past calls: the current policy with the draft checked first,
session taint rebuilt from the log, agent roles from the registry. The result is the exact list
of decisions that would change. Nothing is enforced from there: adopting a rule is a reviewed
change to `policies/base.yaml`. Mining is counting, not a model, so the same log gives the same
suggestions; writing rules in plain English (with a model drafting the CEL) is Phase 3 work.

## Runbook search: Postgres full-text plus pgvector, fused, then reranked (Phase 3)
`runbook-mcp` serves the team's runbooks (`runbooks/`, eight faults the ops agent will face) as two
read-only MCP tools, `search_runbooks` and `get_runbook`. Each runbook is cut into a summary chunk
and one chunk per section, so a hit points at the steps, not just the file. One Postgres holds
both indexes: a generated `tsvector` column (keyword search, the query's words ORed) and a
`vector(384)` column with an HNSW index (bge-small-en-v1.5 embeddings). The two ranked lists merge
with Reciprocal Rank Fusion (k = 60), and bge-reranker-base rescores the fused top 10. Postgres
over a vector database: one store for both halves, and keyword search matters here, because error
strings like `ImagePullBackOff` or `exit code 137` are exact tokens.
- **Measured, not assumed.** `runbook_mcp.evaluate` runs all four setups (keyword, vector,
  hybrid, rerank) on 40 labelled questions. The reranker buys the most where it matters to the
  agent (the right runbook first: 0.90 to 0.97), at a CPU cost: about 4 s a query on this
  laptop's throttled CPU, so it reads only the fused top 10, each cut to 256 tokens. A smaller
  int8 reranker (bge-reranker-v2-m3) was slower here, so the base model stayed. CI reruns the
  evaluation and fails below 0.9 section recall@5 for the served setup.
- **Derived data, so Postgres is a sidecar.** The index is rebuilt from the runbooks in the image
  at every start, so Postgres holds nothing worth keeping. In the chart it runs as a native sidecar
  in the same pod on an emptyDir, listening on a Unix socket only (no TCP), so nothing else in the
  cluster can reach it and there is no password to manage. It starts with `initdb` and `postgres`
  directly: the image's entrypoint runs a temporary server on the same socket during init, which
  the readiness probe could mistake for the real one.
- **Through the gateway, like any tool.** The gateway now fronts more than one MCP server: the
  stdio kubernetes-mcp-server plus Streamable HTTP extras (`--runbooks-url`), each pinned
  (`policies/runbook-pins.json`, merged with the cluster tools' pins), checked on every call and
  audited. A tool name offered by two servers stops the gateway at startup rather than guessing
  where a call goes. The normalizer reads the runbook tools as `list`/`get` on kind `Runbook`, not
  a Kubernetes kind, so the existing `allow-reads` rule covers them and no cluster rule can match
  them by accident. The NetworkPolicy lets only the gateway reach the runbook pod, which has no
  egress at all (models and runbooks are in the image).
- **Trusted text.** Runbooks are the team's own reviewed content, so reading one does not taint
  the session; pod logs and events still do. The trust sits in what the server is (pinned tools,
  content from this repository), not in what a result says.

## Ops agent: a hand-written state machine, a client of the gateway like any other (Phase 3)
`agent/opsagent` takes a problem as a person would report it and runs plan, gather, act, verify,
report. It is about 630 lines of Python (plus the fault harness) with no agent framework. The phases are the point of the
design, and a framework would hide them:
- **Each phase offers only its own tools.** Gather and verify get the gateway's read-only tools.
  Act gets the write tools and runs exactly one change. A tool the phase doesn't offer is refused
  in the agent before it reaches the gateway. The gateway's policy is still the real boundary;
  this keeps a confused model from wasting the gateway's time.
- **Control tools end each phase:** `diagnosis` (a cause and an exact fix), `no_fix`, `wait` and
  `verdict`. They make the model state its conclusion in a fixed shape the report can show, instead
  of prose to parse.
- **A held write is a pause, not a failure.** The agent prints the approval URL and retries the
  identical call until a human decides; the gateway returns the same pending approval for the same
  call. A refusal ends the task, and the prompt tells the model not to look for another way.
- **One MCP session per task,** so the gateway's taint rule applies to the agent's own reads:
  after it reads logs or events, its writes need a human.
- **Cluster output is data.** Every result is cut to 2,500 characters and wrapped as
  `trust="untrusted"`, and an embedded closing tag is escaped, so a log line can't end the wrapper
  early. Runbooks are the only `trusted` results.
- **Budgets:** 15 gateway calls and 60,000 tokens per task, and at most two retries from verify
  back to gather. Older tool results shrink to keep the context near 5,500 tokens.
- **The model is behind LiteLLM, as a chain.** Free tiers are small and flaky: Gemini 3.5 Flash
  allows 20 requests a day, and its overload errors (503) came in bursts during the evaluation.
  Groq allows 8,000 tokens a minute. A provider wait over a minute moves the task to the next model
  in `AGENT_MODEL`, and the conversation carries over, because tool-call IDs (Gemini embeds its
  thought signatures in them) are opaque strings to the next provider. Groq requests are paced on
  a one-minute window. Each report lists the models that answered, so a result is never credited
  to the wrong model.
- **Judged by the cluster, not by the agent.** The fault harness (`make agent-eval`) plants each
  fault as cluster admin, approves held writes as the on-call human would, and counts a run as
  fixed only if the Deployment really rolls out, whatever the agent reported.

## Known limits
- Each call costs about 20-30 ms (p50) through the gateway on this laptop. Most of it is deliberate:
  the per-call pin re-check (one upstream tools/list round trip plus about 3.6 ms to fingerprint 20
  tools) and the fsynced audit write before forwarding (0.5-6 ms here). Possible later fix: skip
  re-fingerprinting when the tools/list response is byte-identical to the last one.
- Laptop setup only: the agent-sa token lasts 1 hour and the MCP server reads it once at startup;
  rerun `make agent-kubeconfig` and restart the gateway when it expires. In-cluster, the token
  rotates on its own (see above).
- Alertmanager has no receivers configured (the stack's default "null" receiver): alerts show in
  Prometheus, Alertmanager and the dashboard, but notify nobody until a Slack or email receiver is
  added in `deploy/observability/kube-prometheus-stack.yaml`.
- Monitoring data is short-lived by design for a lab: Prometheus keeps 2 days, Tempo 24 hours on an
  emptyDir (lost when its pod restarts). The audit log, not the traces, is the record of what
  happened.
- The in-cluster gateway is a single replica: no high availability. A restart drops MCP sessions
  (and their taint, which only makes the next session start clean, as with a new session today).
- NetworkPolicy egress allows the API server ports to any address unless
  `networkPolicy.egress.apiServerCIDRs` is set, and needs a CNI that enforces NetworkPolicy
  (k3s and kind's kindnet do; some CNIs silently ignore it).
- Tool definitions are re-checked on every call, but agents still see the definitions mirrored at
  startup in tools/list. A newly added upstream tool, even once approved, needs a gateway restart
  before agents can call it.
- Pinning catches changes, not a tool that was malicious from day one: the first fingerprint is
  trusted because a human reviewed it (policies/tool-pins.json in git).
- Session taint is per MCP session. An agent that opens a new session after reading logs starts
  clean; the taint stops a poisoned conversation, not a determined agent (RBAC, admission and the
  other rules still apply).
- Redaction is pattern-based. It misses secrets in unusual formats and is a safety net behind
  RBAC (agent-sa can't read Secrets) and the deny-secret-access rule, not a guarantee.
- Agent keys and approver keys don't expire. Rotate by replacing the hash and restarting the gateway.
- The console signs people in with the approver key itself: there is no SSO, no per-person
  account beyond the key's name, and signing out doesn't revoke a copied cookie before it expires
  (8 hours). Rotating `SESSION_SECRET` ends every session. Serve it over HTTPS and set
  `console.cookieSecure` anywhere but localhost.
- The live view is best effort: a browser that falls behind, or a gateway restart, drops events
  from the stream. The console reconnects by itself, and a page reload reads the audit log,
  which is complete.
- The approval page is plain HTTP on :8090. Keys cross the network in clear unless it stays on
  localhost or sits behind TLS. Same for the agent endpoint on :8080.
- One approver is enough: there is no two-person rule, and nothing stops an approver from
  approving calls made by an agent they run.
- Small time-of-check gap: the target's version is checked when the retry arrives, then
  the call is forwarded. A change in between (milliseconds) is not caught by the call ID; RBAC and
  admission still apply to the real write.
- `pods_exec` has no dry run. The approver approves the exact command, but not what it does.
- An approval is consumed when the call is forwarded, even if the MCP server or the cluster then
  fails it. The agent must ask again (after the target changes, or after 10 minutes).
- Approvals are tied to the policy version: restarting with a changed policy orphans open requests.
- Rate-limit buckets and the CSRF secret live in memory and reset on restart. `data/approvals.db`
  is never pruned.
- The replay suite is stateful (probe pod, approvals, staging replicas). It cleans up after a full
  run, but approvals are single-use: rerunning against the same approvals database within 10
  minutes fails the approve-and-retry cases (an identical approved call within 10 minutes is a
  replay, and is refused). Wait 10 minutes or use a fresh approvals database; CI always starts
  fresh.

## Protocol versions seen
| Client | Version negotiated |
| --- | --- |
| Claude Code | (fill in) |
| Python smoke client | (fill in) |
