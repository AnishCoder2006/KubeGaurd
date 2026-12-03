# Service with no endpoints: traffic goes nowhere

ID: service-no-endpoints. Covers: Service has no endpoints, connection refused through Service, selector doesn't match pods, wrong targetPort, empty EndpointSlice, 503 from ingress.

## Symptoms

Requests to the Service fail (connection refused, timeouts, 503 from an ingress) although the
pods are running. The Service's EndpointSlice is empty, or lists the pods on the wrong port.

## Likely causes

- The Service's `selector` doesn't match the pods' labels (a typo, or the labels changed in a
  new Deployment version).
- The pods are not Ready, so they are left out of the endpoints (see `probe-failures`).
- `targetPort` doesn't match the port the container listens on.
- The Service and the pods are in different namespaces.

## Check

1. Get the Service (`resources_get`): note its `selector`, `port` and `targetPort`.
2. List the pods with that selector (`pods_list_in_namespace` with a label selector). No pods
   means the selector is wrong; pods that are not Ready means a probe problem.
3. Get the EndpointSlices for the Service (`resources_list`, kind EndpointSlice, label
   `kubernetes.io/service-name`): empty, or the wrong port.
4. Compare `targetPort` with the container's `containerPort` and the port the program uses.

## Fix

- Make the Service's selector and the pod template's labels agree. Change the Service, not the
  running pods: pod labels come from the Deployment and come back on the next rollout.
- Set `targetPort` to the port the container listens on (by name or number).

## Verify

The EndpointSlice lists the ready pods on the right port, and a request through the Service gets
an answer.
