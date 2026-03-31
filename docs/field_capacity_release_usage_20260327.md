# 现场发布版启动与压测说明

## 1. 构建发布文件

```powershell
.\scripts\build_windows.ps1
```

构建完成后应得到：

- `dist/windows/amd64/httpoversip.exe`
- `dist/windows/amd64/loadtest.exe`
- `dist/windows/amd64/synthetic_origin.exe`

## 2. 默认现场参数

- 上级域本地 SIP：`38.120.2.92:5060/UDP`
- 上级域编号：`31010900002000000001`
- 上级视角下的下级安全边界：`38.120.3.138:5060/UDP`
- 下级域本地 SIP：`15.169.35.59:5060/UDP`
- 下级域编号：`31010900002000000002`
- 下级视角下的上级安全边界：`15.169.35.5:5060/UDP`
- RTP 端口范围：`20000-20999/UDP`
- 本地映射端口范围：`8000-9000/TCP`
- 上级代理映射发布地址：`38.120.3.138:8086`
- 下级真实资源地址：`http://15.169.129.50:8086`

> 说明：下级域本域地址原始输入为 `.169.35.59`，默认模板按 `15.169.35.59` 落地；如现场最终地址不同，只需改下级 bootstrap/topology。

## 3. 上级域启动

```powershell
.\scripts\start_gateway_upstream.ps1
```

等价命令：

```powershell
.\dist\windows\amd64\httpoversip.exe -config .\configs\field\upstream\bootstrap.json
```

## 4. 下级域启动

```powershell
.\scripts\start_gateway_downstream.ps1
```

等价命令：

```powershell
.\dist\windows\amd64\httpoversip.exe -config .\configs\field\downstream\bootstrap.json
```

## 5. 并发阶梯压测

- 单路档位：`2MB / 4MB / 8MB`
- 并发档位：`50 / 100 / 150 / 200`
- SIP 端口：`5060/UDP`
- RTP 端口：`20000-20999/UDP`
- 建议外部访问入口：`http://38.120.3.138:8086/`

```powershell
.\scripts\validate_gateway_ladder.ps1 -Profile 2MB -Target http://127.0.0.1:8086/ -OutputDir .\artifacts\field-ladder-2mb
```

## 6. 诊断采集

```powershell
.\scripts\collect_gateway_diagnostics.ps1 -BaseUrl http://127.0.0.1:9090 -Token dev-boundary-token-change-me -OutputDir .\artifacts\diagnostics-upstream
```

日志与采样结果回传后，可继续做吞吐、丢包、重传、RTO 和瓶颈调优。
