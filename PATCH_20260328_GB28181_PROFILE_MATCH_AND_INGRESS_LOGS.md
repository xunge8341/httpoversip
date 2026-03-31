# Patch 2026-03-28: GB28181 profile match and ingress logs

This patch fixes one root cause: standard GB28181 REGISTER / SIP signaling could arrive as `codec-sip` but fail to enter the GB28181 packet processor because the decoded SIP message did not get the `gb28181` profile on ingress.

Included changes:

1. `transport/codec-sip/gb28181/profile.go`
   - Broaden profile matching so standard GB28181 REGISTER / MESSAGE / SUBSCRIBE / NOTIFY / INVITE / ACK / BYE signaling with numeric SIP device IDs is classified as `gb28181`, even without XML payload.

2. `transport/gb28181/packet_processor.go`
   - Add a fallback matcher for SIP packets that look like standard GB28181 signaling.
   - Infer `gb28181` profile on ingress when the SIP packet matches GB28181 device-ID heuristics.
   - Add ingress verification logs for received SIP packets.

3. `transport/engine.go`
   - Add raw-frame preview logs for SIP ingress decode and decode failure paths, to verify what was actually received on UDP ingress.

No GB28181 standard REGISTER / 200 OK / keepalive semantics are intentionally changed by this patch.
