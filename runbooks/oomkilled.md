# OOMKilled: a container uses more memory than its limit

ID: oomkilled. Covers: OOMKilled, exit code 137, out of memory, memory limit too low, container killed, restarts under load.

## Symptoms

The container restarts and its last state shows `reason: OOMKilled` with exit code 137. It may
work for a while and then die, often under load. Restarts can turn into `CrashLoopBackOff`.

## Likely causes

- The memory limit is lower than what the program really needs.
- The program leaks memory and grows until it hits the limit.
- The program sizes itself from the node's memory instead of its limit (some runtimes do this by
  default) and allocates more than it is allowed.

## Check

1. Confirm it was memory: `pods_get` shows `lastState.terminated.reason: OOMKilled`. Exit code
   137 without that reason can also be a kill for other reasons (a failed liveness probe).
2. Read the container's `resources.limits.memory` and `requests.memory` in the Deployment.
3. If metrics are available, compare the memory use just before the kill with the limit
   (`pods_top`).

## Fix

- Raise the memory limit to what the program needs plus some headroom, and set the request
  close to normal use so the scheduler places it on a node with room.
- If memory keeps growing, it is a leak: a higher limit only delays the kill. Report it.
- Keep the change small and in one Deployment at a time; production changes need an approver.

## Verify

The new pods keep running past the point where they used to die, the restart count stays at 0,
and no new `OOMKilled` appears in the pod status.
