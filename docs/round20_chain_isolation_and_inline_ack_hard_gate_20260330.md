# Round20 chain isolation and inline-ack hard gate

## What was still wrong
- transfer-open still had a second explicit tx-* MESSAGE response path
- compact transfer-management responses could lose promoted headers such as total length
- unrelated signaling and retry traffic could therefore interfere with session-control completion

## What changed
- control-only transfer responses are rejected if any code path attempts to fork an explicit tunnel packet
- compact transfer-management responses now preserve promoted transfer headers on-wire
- legacy explicit-response fallback, if exercised, reuses the original request id as Call-ID to reduce chain ambiguity

## Goal
Keep register/keepalive/catalog separate from session-control, and keep session-control separate from data-plane bring-up.
