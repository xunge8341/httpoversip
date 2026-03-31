# 现场联调配置包：一映射一端口 / 下级 resources 真源

- 从上级入口请求：`GET http://<GA_IP>:8086/<path>?<query>`
- 上级 `proxy_mappings.json`：入口与 `resource_code`
- 下级 `resources.json`：真实 `target_url`
- 下级 `proxy_mappings.json`：当前主干链路置空，避免双轨
- 当前包已将主链 Bearer Token 置空，优先跑通执行链路
