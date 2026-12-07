违规时，limiter 可以向 `WEBHOOK_URL` 发送 HTTP POST（两种模式均支持）。每个请求均附带 `X-Timestamp`（发送时的 Unix 时间）。设置 `WEBHOOK_SECRET` 后，还会添加以下请求头：

| 请求头 | 内容 |
|-----------|------------|
| `X-Signature-V2` | `sha256=<hex>`——对字符串 `<X-Timestamp>.<请求体>` 计算 HMAC-SHA256。**推荐的校验方式**：签名同时覆盖时间，因此使用新 `X-Timestamp` 重放的请求无法通过验证。应拒绝 `X-Timestamp` 距今超过几分钟的请求 |
| `X-Signature` | `sha256=<hex>`——仅对请求体计算 HMAC-SHA256。为兼容性而保留：防篡改，但不防重放 |
| `X-Webhook-Secret` | 原始密钥，用于直接比对。任何看到一次请求的人都能得知密钥，并为任意内容签名——如果接收端验证签名，请设置 `WEBHOOK_SECRET_HEADER=false` |

接收端校验（伪代码）：`hmac_sha256(secret, ts + "." + body) == header["X-Signature-V2"]` 且 `now − ts < 300`。

发送不会阻塞监控循环。遇到网络错误、5xx 或 429 时会重试（最多 3 次尝试）；4xx 被视为接收端主动拒绝，不再重试。服务停止时事件不会丢失：收到 SIGTERM 后，limiter 会等待发送完成，而不是将其丢弃。

**请求体示例**：

```json
{
  "event": "violation_detected",
  "action_mode": "auto",
  "user": {
    "user_id": 123,
    "username": "john",
    "email": "john@example.com",
    "telegram_id": 123456789,
    "subscription_url": "https://panel.example.com/sub/abc"
  },
  "violation": {
    "ips": [
      { "ip": "1.2.3.4", "node_name": "DE-1", "node_uuid": "node-uuid-1", "last_seen": "2025-11-29T12:00:00Z", "asn": 24940, "asn_org": "Hetzner Online GmbH" },
      { "ip": "5.6.7.8", "node_name": "US-1", "node_uuid": "node-uuid-2", "last_seen": "2025-11-29T12:01:00Z" }
    ],
    "ip_count": 5,
    "device_limit": 3,
    "tolerance": 1,
    "effective_limit": 4,
    "violation_count_24h": 3,
    "device_group_count": 5,
    "grouping_mode": "ip"
  },
  "action": { "auto_disable_duration_min": 10 },
  "timestamp": "2025-11-29T12:05:00Z"
}
```

| 字段 | 说明 |
|------|----------|
| `event` | 封禁时为 `violation_detected`；容差范围内告警时为 `soft_violation_detected`（`AUTO_NOTIFY_SOFT`） |
| `action_mode` | `manual` 或 `auto` |
| `user` | 用户数据（user_id、username、email、telegram_id、subscription_url） |
| `violation.ips` | 活跃 IP，以及对应节点和最近活跃时间 |
| `violation.ip_count` | 不重复的 IP 数量 |
| `violation.device_limit` / `tolerance` / `effective_limit` | 限额、容差和有效限额（`device_limit + tolerance`） |
| `violation.violation_count_24h` | 24 小时内的违规次数 |
| `violation.grouping_mode` | 设备计数依据：`ip`、`subnet` 或 `asn` |
| `violation.device_group_count` | 所选模式下最终的“设备”数量——用于与限额比较的就是此值 |
| `violation.subnet_count` / `asn_group_count` | 子网 / ASN 分组数量。仅在启用对应模式时出现 |
| `violation.ips[].asn` / `asn_org` | 网络服务商的 ASN 编号和名称。仅在 MaxMind 数据库已加载且成功解析 ASN 时出现 |
| `action.auto_disable_duration_min` | 停用时长，单位为分钟（0 = 永久） |
| `timestamp` | 检测时间（ISO 8601） |
