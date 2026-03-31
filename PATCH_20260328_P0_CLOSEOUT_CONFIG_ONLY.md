# PATCH 20260328 P0 closeout (config-only runtime + partial P0 tightening)

## Included in this stage
- Removed environment-variable override logic from `hostbuilder/config.go`; startup now resolves from config files only.
- `profile_name` now resolves to real overlay files when present (`profiles/<name>/transport.json`, `profiles/<name>/guardrails.json`), with fallback to `configs/profiles/<name>/...`.
- JSON overlay loading is now merged before strict decoding, so partial profile overlays can coexist with strict schema decoding on the final merged document.
- Added config-file knobs for:
  - `transport.proxy.request_body_spool_threshold_bytes`
  - `transport.proxy.range_fetch_chunk_bytes`
- Continued the P0 request-path tightening:
  - large request bodies still spool to temp files
  - tunnel control is now built lazily so direct paths do not immediately read temp-file bodies back into memory
- All shipped guardrail examples now set `allow_env_override=false`.

## Still not closed in this stage
- Cross-boundary large response transport is still the transitional `Range` chunk streaming model, not a final transfer-session protocol.
- Inbound tunnel execution still reads each chunk response fully before returning a control payload; this is acceptable for the current small-chunk transitional model, but not the final design.
- Multi-range responses remain unsupported.
- I did not get a stable full `go test` pass because the container reset repeatedly during test execution.
