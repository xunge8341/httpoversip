# 现场网关性能 / 带宽验证说明

见脚本：
- scripts/start_synthetic_origin.*
- scripts/validate_gateway_ladder.*
- scripts/collect_gateway_diagnostics.*

现场模板配置：
- configs/field/upstream
- configs/field/downstream

约束：SIP 5060，RTP 20000-21999，SIP/RTP 全走 UDP，单路档位 2MB/4MB/8MB，并发阶梯 50/100/150/200。
