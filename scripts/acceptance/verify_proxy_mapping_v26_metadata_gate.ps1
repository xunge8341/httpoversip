$ErrorActionPreference = "Stop"
go test ./transport/proxy -run TestParseTransferSessionResponseRequiresPositiveTotalLength -count=1
