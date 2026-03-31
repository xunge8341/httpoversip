# Patch 2026-03-28 standard signaling ingress fix

This patch fixes the remaining issue where standard SIP/GB28181 ingress packets were still rejected by the private auth filter on the passive/upstream node.

Included changes:

1. `transport/filter/auth_filter.go`
   - Standard SIP / GB28181 requests and responses are now bypassed based on decoded SIP protocol/codec, SIP start-line/CSeq, and XML body inspection.
   - Proprietary `DeviceControl` tunnel signaling remains protected by auth.

2. `transport/io_runtime.go`
   - Ingress `ErrAbort` (including auth filter aborts) is treated as a soft drop instead of a runtime-fatal receive loop error.
   - Unknown codec / codec-unknown / context-canceled ingress paths are also soft-dropped.

This patch does not intentionally change GB28181 REGISTER / keepalive / SIP response semantics.
