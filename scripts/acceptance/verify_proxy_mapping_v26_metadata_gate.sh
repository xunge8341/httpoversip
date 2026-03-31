#!/usr/bin/env bash
set -euo pipefail
go test ./transport/proxy -run TestParseTransferSessionResponseRequiresPositiveTotalLength -count=1
