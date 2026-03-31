# 100 路 1080p 门禁报告

- 生成时间：2026-03-28T07:20:00.513341+00:00
- 总结果：PASS

## download

- 结果：PASS
- 问题：无

### rung=50 PASS
- success_rate: PASS (actual=1.0, expected=0.99)
- failure_rate: PASS (actual=0.0, expected=0.01)
- average_throughput_bps: PASS (actual=5600000.0, expected=4000000)
- first_byte_p95_ms: PASS (actual=2100.0, expected=5000)
- required_status_codes: PASS (actual=[200], expected=[200])

### rung=100 PASS
- success_rate: PASS (actual=0.997, expected=0.99)
- failure_rate: PASS (actual=0.003, expected=0.01)
- average_throughput_bps: PASS (actual=4300000.0, expected=4000000)
- first_byte_p95_ms: PASS (actual=4300.0, expected=5000)
- required_status_codes: PASS (actual=[200], expected=[200])

## playback

- 结果：PASS
- 问题：无

### rung=50 PASS
- success_rate: PASS (actual=1.0, expected=0.99)
- failure_rate: PASS (actual=0.0, expected=0.01)
- average_throughput_bps: PASS (actual=2800000.0, expected=2000000)
- first_byte_p95_ms: PASS (actual=1500.0, expected=3000)
- required_status_codes: PASS (actual=[206], expected=[206])
- partial_content_ok: PASS (actual=500, expected=1)

### rung=100 PASS
- success_rate: PASS (actual=0.996, expected=0.99)
- failure_rate: PASS (actual=0.004, expected=0.01)
- average_throughput_bps: PASS (actual=2300000.0, expected=2000000)
- first_byte_p95_ms: PASS (actual=2600.0, expected=3000)
- required_status_codes: PASS (actual=[206], expected=[206])
- partial_content_ok: PASS (actual=996, expected=1)

