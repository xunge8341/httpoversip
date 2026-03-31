# Patch 2026-03-28 ingress/runtime follow-up

This package additionally fixes three ingress/runtime issues:

1. `transport/codec_resolver.go`
   - Add raw-frame SIP/GB28181 sniffing for inbound UDP payloads.
   - Standard SIP messages like `REGISTER sip:...` and `SIP/2.0 200 OK` no longer depend on pre-populated protocol/codec metadata.

2. `transport/io_runtime.go`
   - UDP read timeouts are treated as soft receive conditions instead of runtime-fatal errors.
   - Unsupported/unknown ingress codec decode failures are downgraded to warn+drop.

3. Prior fixes preserved in this package:
   - `auth_filter` decoupled from standard GB28181 signaling.
   - packet-level filter aborts no longer tear down the runtime.
   - startup reachability checks only apply on the node that actually executes the target.
   - `resolveExposurePeerDeviceID(...)` build fix included.
