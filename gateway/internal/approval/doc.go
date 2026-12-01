// Package approval holds risky calls until a human approves them (week 4).
//
// To build: call ID = SHA-256 of RFC 8785 canonical JSON of {tool, args, agent, policy version,
// target resourceVersion}; SQLite table of pending/approved/denied/used requests; approval page
// on :8090 with a separate approver key, CSRF token and X-Frame-Options: DENY; single-use,
// 10-minute expiry. See the Phase 1 plan, Week 4 Days 2-3.
package approval
