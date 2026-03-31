# PATCH 2026-03-28: hard-disable auth filter in code and add downstream trace logs

## Scope
1. `hostbuilder/builder.go`
   - Stop installing `auth_filter` into the transport engine.
   - Emit a startup warning so现场日志能明确看到当前二进制已代码层关闭 auth filter。
2. `transport/gb28181/packet_processor.go`
   - Add `control_request_dispatch` business log before dispatching tunnel requests.
3. `transport/proxy/tunnel_request_handler.go`
   - Add `inbound_tunnel_request_received` and `inbound_tunnel_request_prepared` logs with mapping/request/target fields.
4. `transport/io_runtime.go`
   - Treat per-request `context canceled` / `context deadline exceeded` as soft egress drops instead of runtime-fatal send loop errors.

## Purpose
- 先把现场残留的 `auth_filter invalid auth token` 从代码层硬切掉。
- 让下游能直接看到 tunnel request 是否到达、映射到哪个 target URL。
- 避免单个请求 deadline 把整个 dataplane runtime 带崩。
