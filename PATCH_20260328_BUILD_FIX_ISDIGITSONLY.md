# Patch 2026-03-28 build fix: isDigitsOnly

This package adds the missing helper:

- `transport/gb28181/packet_processor.go`
  - `func isDigitsOnly(value string) bool`

Purpose:
- Fix `undefined: isDigitsOnly`
- Restore `go vet` / `go build` for `./hostbuilder/gateway`
