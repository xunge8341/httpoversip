# 192.168.137.x 安全边界完整配置

- 上级 SIP: 192.168.137.43:5060/UDP
- 下级 SIP: 192.168.137.1:5060/UDP
- 上级代理入口: 192.168.137.43:16888
- 下级真实资源: http://192.168.137.43:80
- 资源编码: lan.secure.http.16888
- 传输鉴权 token: lab-sec-boundary-token-192-168-20260328
- 下级注册口令: lab-register-pass-192168-20260328

本套配置已开启：
- transport.auth_token
- proxy.strict_boundary_mode=true
- transport.secure_boundary=true

启动时分别使用 upstream/bootstrap.json 与 downstream/bootstrap.json。
