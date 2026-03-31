V14 merged delivery
- fixed transport/proxy focused test compile error by renaming duplicate mustParseURL helper in strict_boundary_wire_budget_test.go
- added deterministic transfer session id generation for transfer-open/upload-open on downstream
- added upstream fallback injection of derived transfer session id when SIP 200 ACK lacks promoted transfer headers
- kept xfer-open classification fix and peer-wait behavior from prior deliveries
