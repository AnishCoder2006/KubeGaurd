# CrashLoopBackOff: a container keeps crashing

ID: crashloopbackoff. Covers: CrashLoopBackOff, Back-off restarting failed container, high restart count, container exits right after starting, exit code 1.

## Symptoms

The pod's status shows `CrashLoopBackOff` and its restart count keeps going up. Between attempts
Kubernetes waits longer each time (10 s, 20 s, 40 s, up to 5 minutes), so the pod spends most of
its time not running. Events show `Back-off restarting failed container`.

## Likely causes

- The program exits on start: a bad command or arguments, a missing file, a typo in the entry point.
- A required setting is missing or wrong: an environment variable, a config file, a flag.
- A dependency it needs at start (a database, another service) is unreachable, and it exits
  instead of retrying.
- The liveness probe kills a healthy but slow container (see the `probe-failures` runbook).
- The container runs out of memory (exit code 137, see `oomkilled`).

## Check

1. Look at the pod's last state: `pods_get` (or `kubectl describe pod`) shows the container's
   `lastState.terminated` with its exit code and reason. Exit code 1 or 2 usually means the
   program itself failed; 137 means it was killed (often memory); 127 means the command was not
   found.
2. Read the logs of the crashed attempt, not the current one: `pods_log` with `previous: true`
   (`kubectl logs <pod> --previous`). The last lines usually name the error.
3. Read the events: `events_list` for the namespace. Look for `Back-off`, `Killing` and probe
   failures.
4. Compare the Deployment's command, args and environment with what the program expects
   (`resources_get` on the Deployment).

## Fix

- Wrong command or arguments: correct `command`/`args` in the Deployment and apply it.
- Missing or wrong setting: fix the environment variable or the ConfigMap it comes from.
- Dependency not ready: make the program retry, or add an init container that waits for it.
- Never "fix" a crash loop by deleting the pod: the Deployment recreates it with the same
  problem. Change the Deployment instead.

## Verify

Watch the new pods: the restart count stays at 0, the pod becomes `Running` and `Ready`, and the
events show no new `Back-off`. Give it a minute: a crash can take a few seconds to appear.
