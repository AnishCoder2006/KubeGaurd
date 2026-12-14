# Third-party notices

KubeGuard's own code is proprietary (see [LICENSE](LICENSE)). This file lists everything in or used
by the repository that was written by someone else, with its source and license.

It has four parts:

1. Material **inside this repository** that was copied or adapted.
2. Software **downloaded at build or deploy time** and not stored in the repository.
3. **Package dependencies** installed by Go, pip and npm.
4. Licenses that need a **closer look** before the code is licensed onward.

Checked on 2026-12-14 against the files on the `licensing-prep` branch, the installed packages'
metadata, and the upstream projects' published licenses.

## 1. Copied or adapted material in this repository

| Path | What it is | Source | License | Attribution |
|---|---|---|---|---|
| `console/public/assets/moments/` (`lib.js`, `moments.js`, `iris-opens/moment.js`, `iris-opens/moment.css`) | The landing page's entrance animation ("iris-opens" moment) and its loader | Adapted from the taste-skill design kit v2.5.1, https://github.com/Leonxlnx/taste-skill. The files were changed from the originals. | MIT | Copyright (c) 2026 Leonxlnx. The license text is kept in `console/public/assets/moments/LICENSE`. |
| `runbooks/*.md` | The eight troubleshooting runbooks | Written for this project, based on the Kubernetes documentation pages "Debug Pods", "Debug Running Pods", "Debug Services", "Deployments", "Configure Liveness, Readiness and Startup Probes" and "Assign Memory Resources to Containers and Pods" | CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/). The runbooks are distributed under the same license, as `runbooks/README.md` states. | © The Kubernetes Authors. **These files are not covered by the proprietary LICENSE.** |
| `docs/tools-snapshot.json` | A captured copy of kubernetes-mcp-server v0.1.3's tool names, descriptions and input schemas, used to review the tools | https://github.com/containers/kubernetes-mcp-server | Apache-2.0 | © the kubernetes-mcp-server authors |
| `policies/tool-pins.json`, `deploy/helm/kubeguard/files/tool-pins.json` | SHA-256 fingerprints of those tool definitions, plus each tool's name | Derived from kubernetes-mcp-server v0.1.3 | Apache-2.0 (for the tool names) | As above |

**Design guidance, not copied code.** The console's landing page and its font pairing were designed
with the taste-skill kit's guidance (MIT, same source as above), as comments in
`console/app/page.tsx`, `console/app/landing.css` and `console/app/layout.tsx` say. The kit itself
is installed locally under `.claude/skills/`, which git ignores, and is not part of the repository.

**Images.** The three images in `docs/img/` are screenshots of this project's own console. They
contain no third-party images or logos beyond the console's own icons, which come from Lucide
(ISC, see part 3).

**Fonts.** The console uses Geist and Geist Mono by Vercel, under the SIL Open Font License 1.1.
`next/font/google` downloads them at build time. No font files are stored in the repository.

## 2. Downloaded at build or deploy time

None of these are stored in the repository. They are fetched by the Dockerfiles, the Makefile or
the Helm chart.

| Component | Used by | Source | License |
|---|---|---|---|
| kubernetes-mcp-server v0.1.3 binary | Gateway image (`gateway/Dockerfile`, checked against a pinned SHA-256); `npx` when run locally | https://github.com/containers/kubernetes-mcp-server | Apache-2.0 |
| BAAI/bge-small-en-v1.5 (ONNX build from Qdrant/bge-small-en-v1.5-onnx-Q) | Runbook search embeddings (`runbook-mcp/Dockerfile`) | https://huggingface.co/BAAI/bge-small-en-v1.5 | MIT |
| BAAI/bge-reranker-base | Runbook search reranking | https://huggingface.co/BAAI/bge-reranker-base | MIT |
| Base images: `golang:1.27`, `gcr.io/distroless/static-debian12`, `gcr.io/distroless/nodejs22-debian12`, `python:3.12-slim`, `node:22-alpine` | Container builds | Docker Hub, Google distroless | Various open-source licenses (BSD-3-Clause for Go, Apache-2.0 for distroless, Debian and Alpine packages under their own licenses) |
| `pgvector/pgvector:0.8.7-pg17` | Runbook search database | https://github.com/pgvector/pgvector | PostgreSQL License |
| kube-prometheus-stack chart 94.4.0 (Prometheus, Alertmanager, Grafana) | Optional monitoring (`make monitoring`) | https://github.com/prometheus-community/helm-charts | Charts and Prometheus: Apache-2.0. **Grafana: AGPL-3.0.** |
| Grafana Tempo chart 1.24.4 | Optional tracing (`make monitoring`) | https://github.com/grafana/helm-charts | Chart: Apache-2.0. **Tempo: AGPL-3.0.** |
| `grafana/otel-lgtm` image | Optional local observability (`make observe`) | https://github.com/grafana/docker-otel-lgtm | Contains AGPL-3.0 components (Grafana, Tempo, Loki) |

## 3. Package dependencies

Exact versions are pinned in `gateway/go.mod` and `go.sum`, `agent/pyproject.toml`,
`runbook-mcp/pyproject.toml`, and `console/package-lock.json`.

**Go (gateway), direct dependencies:**

| Module | Version | License |
|---|---|---|
| cel.dev/cel-go | v0.33.4 | Apache-2.0 |
| github.com/gowebpki/jcs | v1.0.2 | Apache-2.0 |
| github.com/modelcontextprotocol/go-sdk | v1.9.0 | Apache-2.0 |
| github.com/pmezard/go-difflib | v1.0.0 | BSD-3-Clause |
| github.com/prometheus/client_golang | v1.25.0 | Apache-2.0 |
| go.opentelemetry.io/otel and its exporters, metric, sdk and trace modules | v1.47.0 (prometheus exporter v0.69.0) | Apache-2.0 |
| golang.org/x/sync, golang.org/x/time | v0.24.0, v0.16.0 | BSD-3-Clause |
| gopkg.in/yaml.v3 | v3.0.1 | MIT and Apache-2.0 |
| modernc.org/sqlite | v1.64.0 | BSD-3-Clause |

**Python (agent and runbook search), direct dependencies:**

| Package | Version | License |
|---|---|---|
| litellm | 1.112.1 | MIT |
| mcp | 2.3.0 | MIT |
| PyYAML | 6.0.4 | MIT |
| fastembed | 0.9.1 | Apache-2.0 |
| psycopg[binary] | 3.3.9 | **LGPL-3.0-only** |
| pgvector | 0.5.1 | MIT |
| pytest (tests only) | 9.2.0 | MIT |

Indirect Python packages are under MIT, BSD, Apache-2.0, PSF and similar permissive licenses, except
`certifi` (MPL-2.0) and `tqdm` (MPL-2.0 and MIT).

**npm (console), direct dependencies:**

| Package | Version | License |
|---|---|---|
| @animate-ui/react | 2.4.6 | **MIT with Commons Clause**, © 2025 Elliot Sutton |
| jose | 6.2.19 | MIT |
| lucide-react | 1.86.0 | ISC |
| motion | 14.14.0 | MIT |
| next | 16.4.6 | MIT |
| react, react-dom | 19.3.1 | MIT |
| server-only | 0.0.1 | MIT |
| tailwindcss (dev) | 4.3.5 | MIT |
| @playwright/test (dev) | 1.65.2 | Apache-2.0 |

Of the 379 console packages installed by `npm ci` on Windows (the lockfile lists 450, some of them
for other platforms), almost all are MIT, ISC, Apache-2.0 or BSD. The exceptions
are `@animate-ui/react` (above), `@img/sharp-*` (Apache-2.0 and LGPL-3.0-or-later, the image
library Next.js uses), `caniuse-lite` (CC BY 4.0, data), and the build-time tools `lightningcss` and
`axe-core` (MPL-2.0).

## 4. Licenses that need a closer look

These do not stop the code from being used, but they matter for anyone licensing it onward. This is
not legal advice.

- **`@animate-ui/react` (MIT with Commons Clause).** It may be used in a product, including
  commercially, but its components may not be sold or redistributed "in their original form". The
  repository does not contain its code. The console imports it in `console/components/motion.tsx`,
  `console/components/live.tsx` and `console/components/nav.tsx`.
- **`runbooks/` (CC BY 4.0).** Anyone using these files must credit the Kubernetes Authors, and the
  files cannot be placed under the proprietary license.
- **`psycopg` and `sharp` (LGPL-3.0).** Used as unmodified, separately installed libraries.
- **Grafana and Tempo (AGPL-3.0).** Optional monitoring, installed at deploy time from their own
  charts and images. KubeGuard's code does not include or modify them.
