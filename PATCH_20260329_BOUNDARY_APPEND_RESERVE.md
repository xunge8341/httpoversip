# PATCH 2026-03-29：安全边界附加字节预留收口

## 结论
在存在网络安全边界的部署环境下，链路真实可用 UDP payload 预算不能只按 `MTU - IP/UDP 头` 计算；还必须再预留一段 **boundary append reserve**，给边界附带的认证/封装/审计字节。

本补丁新增统一配置：

- `transport.boundary_append_reserve_bytes`

并把该配置同时收口到：

1. **UDP egress MTU budget**
2. **GB28181 / SIP fragmentation envelope reserve**

这样可以避免“规划阶段认为可发送，但真正上网口时被边界附带字节顶爆”的预算失配。

## 默认值策略

- 普通环境：`boundary_append_reserve_bytes = 0`
- `secure_boundary` 场景默认：`boundary_append_reserve_bytes = 256`

该值可按现场边界实际附带字节数继续上调。
