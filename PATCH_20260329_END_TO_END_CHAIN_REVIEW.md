# PATCH 2026-03-29: end-to-end chain review

This pass reviewed the whole chain instead of only tuning one error site.

## End-to-end conclusions

1. REGISTER / peer availability is no longer the blocker.
2. Upstream still correctly classifies the mapped GET as a long transaction with fragmented business response.
3. `RequestTransferOpen` reaches the downstream handler, but management responses must stay off the normal planner path.
4. SIP-header promotion is the correct place for transfer metadata.
5. A remaining semantic mismatch existed on upload flows: `RequestUploadTransferClose` success returns the final business HTTP response and must not be treated as a pure management ACK.

## Contract after this patch

### Compact management responses
- `RequestTransferOpen`
- `RequestTransferClose`
- `RequestUploadTransferOpen`
- `RequestUploadTransferChunk`
- `RequestUploadTransferClose` only while still reporting management/progress state

These now stay header-only, single `ResponseEnd`, inline, and planner-bypassed.

### Normal business responses
- regular tunnel responses
- successful `RequestUploadTransferClose` after origin execution

These stay on the normal planner / fragmentation path.

## Files changed
- `transport/proxy/tunnel_request_handler.go`
- `transport/proxy/resilience.go`
- `transport/proxy/transfer_chain_review_test.go`
