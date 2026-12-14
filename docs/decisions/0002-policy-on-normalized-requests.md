# ADR 0002: Decide on what a call does, with first-match CEL rules and default deny

**Status:** accepted (Phase 1, December 2026)

## Context

The upstream's tools are general. `resources_create_or_update` takes any YAML, so the same tool
can create a ConfigMap in a sandbox namespace or a ClusterRoleBinding to `cluster-admin`. A policy
keyed on tool names would have to allow or block both.

## Decision

Before the policy runs, the normalizer (`gateway/internal/normalize/`) turns each call's arguments
into a list of plain requests: verb, API group, kind, namespace, name, and risk flags such as
`privileged`, `host-path` or `rbac`. A YAML file with several documents becomes several
requests, each checked on its own.

The policy (`policies/base.yaml`, evaluated by `gateway/internal/policy/`) is an ordered list of
CEL rules. The first rule that matches decides `allow`, `deny` or `approve`. If none matches, the
call is denied. The rules also see the agent, its role and whether its session is tainted.

## Alternatives considered

- **Rules on tool names.** Too coarse, for the reason above.

No other policy language was recorded as considered. CEL is the language Kubernetes uses for
ValidatingAdmissionPolicy, which this project also uses (`deploy/admission/`), and cel-go runs
in-process.

## Consequences

- A manifest that hides a dangerous object next to a harmless one is caught, because each document
  is checked separately (a replay case covers a ConfigMap next to a ClusterRoleBinding).
- The normalizer must understand every tool's arguments. An argument shape it cannot parse is
  denied with "could not work out what this call does", rather than allowed.
- Rule order matters, and a mistake in it is a real risk. Every write is also dry-run as `agent-sa`
  (step 6 in [ARCHITECTURE.md](../../ARCHITECTURE.md)), so a missing deny rule still meets the
  cluster's own refusals before anything changes.
