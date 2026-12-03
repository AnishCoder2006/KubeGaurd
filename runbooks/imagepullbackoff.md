# ImagePullBackOff: a container image can't be pulled

ID: imagepullbackoff. Covers: ImagePullBackOff, ErrImagePull, manifest unknown, not found, pull access denied, unauthorized, toomanyrequests, wrong image tag.

## Symptoms

The pod stays in `ErrImagePull`, then `ImagePullBackOff`, and its containers never start. Events
show `Failed to pull image` followed by the registry's error message.

## Likely causes

- The image name or tag is wrong: a typo, a tag that was never pushed, a tag that was deleted.
- The image is private and the pod has no `imagePullSecrets` (or the wrong ones).
- The registry refuses because of a rate limit (`toomanyrequests`) or is unreachable from the node.
- The image has no build for the node's CPU architecture (`no matching manifest`).

## Check

1. Read the events for the pod (`events_list`): the message after `Failed to pull image` says
   which: `not found` or `manifest unknown` (wrong name or tag), `unauthorized` or
   `pull access denied` (credentials), `toomanyrequests` (rate limit).
2. Read the exact image reference in the Deployment (`resources_get`): repository, tag and
   digest. Compare it with a version that is known to work, such as the previous ReplicaSet.

## Fix

- Wrong tag or name: set the correct image in the Deployment and apply it. Prefer a tag that
  exists and is pinned, not `latest`.
- Private image: add the right `imagePullSecrets` to the pod spec (a person must create the
  Secret: agents can't read or write Secrets here).
- Rate limit: wait, use a mirror, or authenticate pulls.

## Verify

The new pod moves past `ContainerCreating` to `Running`, and the events show `Pulled` and
`Started` for the container. The old ReplicaSet scales down once the new pods are ready.
