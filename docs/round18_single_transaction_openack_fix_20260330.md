# Round18 analysis and fix

## Symptom
- upstream enters `rtp_stream` and emits `open_sent`, but later fails with `open_timeout` or `transfer open response missing positive total length`.
- downstream receives the matching `...-xfer-open` request and completes it, yet logs show only `delivery="sip_response_ack"`.

## Root cause
The same transfer-management transaction had two competing ACK paths:
1. outer SIP 200 envelope ACK
2. separate explicit MESSAGE business ACK

That split created ambiguous pairing and timing races.

## Fix
Complete transfer-management business ACK on the original SIP 200 transaction itself.
The outer SIP 200 now carries `ResponseEnd`, `request_id`, ack marker, and promoted transfer headers such as `X-HOS-Transfer-Session-ID` and `X-HOS-Transfer-Total-Length`.

## Changed files
- `transport/gb28181/packet_processor.go`
- `transport/gb28181/sip_ack_chain_test.go`

## Delivery note
This artifact set focuses on the source-level fix and bundle refresh. I did not claim a fresh Windows E2E pass inside this environment.
