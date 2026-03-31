# v9 verify + single-host fix

- 修复 `transport/gb28181/sip_ack_chain_test.go` 中未定义的 tunnel stage 常量。
- 修复 `transport/proxy/tunnel_request_handler_test.go` 中 transfer-open 用例的 probe executor，避免误报 `range probe did not return total length`。
- 修正 `artifacts/single_host_10_196_57_191/downstream/base/topology.json`：把下级主动 REGISTER 的 digest 凭据配置到上级 peer 节点。
