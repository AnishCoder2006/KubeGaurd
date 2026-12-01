// Package dryrun asks Kubernetes what a change would do without saving it (week 4).
//
// To build: server-side apply with DryRun=All and FieldManager "kubernetes-mcp-server",
// acting as agent-sa; strip status/managedFields/resourceVersion/uid/generation/
// creationTimestamp/last-applied before diffing; unified YAML diff for the approval page.
// See the Phase 1 plan, Week 4 Day 4.
package dryrun
