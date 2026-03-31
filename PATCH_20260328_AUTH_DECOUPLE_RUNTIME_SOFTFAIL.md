# Patch 2026-03-28

This source package includes three targeted fixes:

1. `transport/filter/auth_filter.go`
   - Standard GB28181 signaling (`REGISTER`, standard `MESSAGE` keepalive, `SUBSCRIBE`, `NOTIFY`, `ACK`, and SIP responses)
     is no longer blocked by the private transport auth boundary.
   - Proprietary tunnel / `DeviceControl` signaling remains protected.

2. `transport/io_runtime.go`
   - Packet-level `ErrAbort` from filters is downgraded to a soft drop with warning logs.
   - A single packet rejected by a filter no longer tears down the whole runtime.

3. `hostbuilder/runtime_config_guardrails.go`
   - HTTP target startup reachability checks are narrowed to the node that actually executes the target.
   - This removes misleading warnings such as a passive/upstream node checking `127.0.0.1:18081` for a downstream-executed target.

No GB28181 standard REGISTER / keepalive / SIP response semantics are intentionally changed by this patch.
