# PATCH 2026-03-29 V21 — proxy mapping chain gate + compact ACK fallback

## What was fixed

This patch closes the remaining gap on the proxy-mapping chain:

- runtime-level death was already pushed down to request-level failure
- but the mapping chain could still stall when a transfer-management ACK did **not** take the inline SIP response path
- in that fallback branch, `ResponseEnd` could still be encoded as a normal XML `MESSAGE`, which is too large under secure-boundary UDP budget

V21 adds a second safety belt:

1. Prefer inline SIP ACK for transfer-management request handling.
2. If inline ACK is not used, fall back to **compact header-only management response**, not a fat XML `MESSAGE`.

## Code changes

### `transport/gb28181/control_wire_headers.go`

Added:

- `isCompactControlOnlyWireControl(control)`
- `isCompactTransferManagementResponse(control)`
- `isTransferManagementRequestID(requestID)`

Also extended compact header parsing/writing to include:

- status code
- reason

### `transport/gb28181/tunnel_runtime.go`

Adjusted the build path so that:

- promoted transfer headers are siphoned **before** compacting
- compact transfer-management responses are emitted as **header-only wire packets**
- compact response packets can still carry promoted `X-HOS-Transfer-*` headers

### `transport/gb28181/compact_management_response_test.go`

Added targeted regression tests for:

- compact management response on-wire size/budget
- compact management response waiter completion on receiver side

### `scripts/acceptance/verify_proxy_mapping_chain_gate_v21.*`

Added Linux/Windows acceptance scripts that gate:

- compact management response wire path
- proxy mapping transfer-chain path
- request-scoped soft failure behavior
- mapping normalization baseline

## Why this matters

The point of V21 is not just “do not crash runtime.”
It is to make the proxy-mapping chain **deterministically recoverable**:

- control plane remains control-only
- data plane remains data-only
- soft send failure remains request-scoped
- transfer-management ACK now has **two valid delivery paths**
