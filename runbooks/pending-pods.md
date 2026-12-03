# Pending: a pod is never scheduled

ID: pending-pods. Covers: Pending, FailedScheduling, Insufficient cpu, Insufficient memory, didn't match node selector, untolerated taint, unbound PersistentVolumeClaim, exceeded quota.

## Symptoms

The pod stays `Pending` with no node assigned. Its containers have not started, so there are no
logs. Events show `FailedScheduling` with a reason.

## Likely causes

- No node has enough free CPU or memory for the pod's requests (`Insufficient cpu`,
  `Insufficient memory`).
- A `nodeSelector` or node affinity matches no node.
- Every node has a taint the pod doesn't tolerate.
- A PersistentVolumeClaim the pod uses is not bound.
- A ResourceQuota in the namespace is used up (the pod is not even created: the ReplicaSet's
  events show `exceeded quota`).

## Check

1. Read the events (`events_list`): the `FailedScheduling` message counts the nodes and says why
   each group was rejected, for example `0/3 nodes are available: 3 Insufficient memory`.
2. Compare the pod's `resources.requests` with what the nodes have free (`nodes_top`, or the
   node's allocatable resources).
3. Check `nodeSelector`, `affinity` and `tolerations` in the Deployment.

## Fix

- Requests too high: lower them to what the program needs.
- Selector or affinity wrong: correct the label it asks for.
- Cluster really full: a person adds capacity or frees it; an agent should report, not delete
  other workloads to make room.

## Verify

The pod gets a node (`spec.nodeName` is set), moves to `ContainerCreating` and then `Running`,
and the events show `Scheduled`.
