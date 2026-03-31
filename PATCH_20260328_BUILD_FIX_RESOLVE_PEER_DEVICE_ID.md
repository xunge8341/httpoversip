# Patch 2026-03-28 Build Fix

This package fixes the compile blocker in:

- `gateway/repository/proxy_mapping_runtime.go`

Added missing function:

- `resolveExposurePeerDeviceID(exposure, topology)`
