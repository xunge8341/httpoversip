# Patch 2026-03-28 register/contact/peer fix

This patch fixes the next blocker after REGISTER decode started working:

1. `transport/gb28181/packet_processor.go`
   - REGISTER peer device ID is now derived from `From` / `Contact` before falling back to request-target/local IDs.
   - REGISTER callback address is normalized from `Contact` into `host:port`.
   - If `Contact` does not carry an explicit port, it falls back to the actual UDP peer address.
   - Subscription dialog `RemoteTarget` is normalized the same way.

2. `transport/gb28181/signaling_packets.go`
   - Standard signaling `Contact` headers now include the local SIP port when available.
   - This prevents malformed callback addressing in follow-up signaling such as catalog SUBSCRIBE.

Expected effect:
- Upstream should register peer `34020000001320000001`, not its own local ID.
- Follow-up catalog subscribe should no longer fail with `invalid port`.
- Standard REGISTER / 200 OK behavior is unchanged.
