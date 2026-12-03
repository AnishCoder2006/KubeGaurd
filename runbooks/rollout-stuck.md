# Rollout stuck: a Deployment update doesn't finish

ID: rollout-stuck. Covers: rollout stuck, ProgressDeadlineExceeded, deployment exceeded its progress deadline, new ReplicaSet not ready, old and new pods side by side, rollback, rollout undo.

## Symptoms

After a change, the Deployment's new pods never become Ready, so old and new pods run side by
side. After the progress deadline (10 minutes by default) the Deployment's `Progressing`
condition turns false with reason `ProgressDeadlineExceeded`.

## Likely causes

- The new version itself is broken: it crashes, can't pull its image, fails its probes or lacks
  its configuration. The rollout stops because the new pods never get Ready.
- There is no room for the extra pods the rollout creates (`maxSurge`), so they stay `Pending`.
- A quota stops the new ReplicaSet from creating pods.

## Check

1. Get the Deployment (`resources_get`) and read its conditions and `updatedReplicas`,
   `readyReplicas` and `unavailableReplicas`.
2. Find the new ReplicaSet's pods and check why they aren't Ready. Use the matching runbook:
   `crashloopbackoff`, `imagepullbackoff`, `probe-failures`, `config-errors` or `pending-pods`.
3. Compare the new pod template with the previous one to see what the change was.

## Fix

- Fix the cause in the Deployment and apply it: a new rollout replaces the broken pods.
- If the fix isn't clear and the service is affected, roll back to the previous version (apply
  the previous pod template, or `kubectl rollout undo`), then investigate.
- Don't delete the old ReplicaSet's pods to "help" the rollout: they are what is still serving.

## Verify

`updatedReplicas` and `readyReplicas` equal the desired replicas, the `Progressing` condition is
true with reason `NewReplicaSetAvailable`, and the old ReplicaSet is scaled to 0.
