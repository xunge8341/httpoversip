# Round22 Linux validation and ACK tolerance fix

- Added `Call-ID -> requestID` correlation fallback for inline SIP 200 acknowledgements in transfer-management control stages.
- Added deterministic `X-HOS-Transfer-Total-Length` backfill from request query for `RequestTransferOpen`.
- Removed `field_template_10_196_57_191/` from the same-PC validation bundle.
