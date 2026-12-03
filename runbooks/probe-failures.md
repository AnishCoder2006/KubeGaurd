# Probe failures: readiness or liveness checks fail

ID: probe-failures. Covers: Readiness probe failed, Liveness probe failed, Unhealthy, connection refused, HTTP probe failed with statuscode 404, pod Running but not Ready, killed by liveness probe.

## Symptoms

- Readiness fails: the pod is `Running` but shows `0/1` ready, and it gets no traffic from its
  Service. Events show `Readiness probe failed`.
- Liveness fails: the container is restarted again and again even though the program looks fine.
  Events show `Liveness probe failed` and `Killing`.

## Likely causes

- The probe checks the wrong port or path (the app listens on 8080, the probe asks 80; the
  health path is `/healthz`, the probe asks `/health`).
- The program starts slowly and the probe begins too early, so liveness kills it before it is up.
- The timeout is shorter than the endpoint's normal response time.
- The endpoint depends on another service, so one outage makes every pod fail its probe.

## Check

1. Read the events (`events_list`): the probe message says what failed, for example
   `connection refused` (nothing listening on that port) or `statuscode: 404` (wrong path).
2. Compare the probe's `port`, `path` and timings in the Deployment with the port the container
   really listens on (`containerPort`, the program's configuration, its startup logs).
3. Check how long the program takes to start (`pods_log`).

## Fix

- Point the probe at the right port and path.
- For slow starts, add a `startupProbe` (or a larger `initialDelaySeconds`) instead of loosening
  liveness for the whole life of the pod.
- Keep liveness checks local to the container: they should not fail because a dependency is down.

## Verify

The pod shows `1/1` ready, the restart count stops rising, the Service lists the pod as an
endpoint, and no new probe failures appear in the events.
