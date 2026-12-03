# Config errors: a missing ConfigMap, Secret or key

ID: config-errors. Covers: CreateContainerConfigError, configmap not found, couldn't find key in ConfigMap, secret not found, environment variable missing, wrong config value, app reads wrong setting.

## Symptoms

- The pod stays in `CreateContainerConfigError`: the container can't be created because a
  ConfigMap, Secret or key it refers to does not exist.
- Or the pod runs but behaves wrongly, or crashes, because a setting has the wrong value.

## Likely causes

- The ConfigMap or Secret named in `envFrom`, `env.valueFrom` or a volume doesn't exist in that
  namespace (a typo, or it was never created there).
- The key named in `configMapKeyRef` or `secretKeyRef` is missing from it.
- The value is present but wrong for this environment (a staging URL in production).
- The ConfigMap was changed but the pods still use the old values: environment variables are read
  only when a container starts.

## Check

1. Read the events (`events_list`) or the pod status: the message names the missing object or
   key, for example `configmap "app-config" not found` or `couldn't find key LOG_LEVEL`.
2. Get the ConfigMap (`resources_get`) and compare its keys with the names the Deployment uses.
3. Compare the values with what the program expects (its startup logs often print the
   configuration it read).

## Fix

- Missing ConfigMap or key: create it, or correct the name the Deployment refers to. Change one
  side only, and keep the names identical.
- Wrong value: fix it in the ConfigMap, then restart the Deployment's pods (a rollout) so they
  read it again.
- Secrets are not readable or writable by the agent here: report what is missing for a person
  to add.

## Verify

The pod moves past `CreateContainerConfigError` to `Running`, and the program's logs show the
expected settings.
