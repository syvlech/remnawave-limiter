On a violation the limiter can send an HTTP POST to `WEBHOOK_URL` (works in both modes). Every request carries `X-Timestamp` (unix send time). When `WEBHOOK_SECRET` is set, these headers are added:

| Header | Contents |
|--------|----------|
| `X-Signature-V2` | `sha256=<hex>` — HMAC-SHA256 of the string `<X-Timestamp>.<body>`. **Recommended check:** the signature covers the time too, so a replayed request with a fresh `X-Timestamp` fails it. Reject requests whose `X-Timestamp` is older than a few minutes |
| `X-Signature` | `sha256=<hex>` — HMAC-SHA256 of the body only. Kept for compatibility: protects against tampering, not against replay |
| `X-Webhook-Secret` | The raw secret, for a simple match. Anyone who sees one request learns the secret and can sign anything — set `WEBHOOK_SECRET_HEADER=false` if the receiver verifies the signature |

Receiver check (pseudocode): `hmac_sha256(secret, ts + "." + body) == header["X-Signature-V2"]` and `now − ts < 300`.

Delivery does not block the monitoring loop. On a network error, 5xx or 429 it is retried (up to 3 attempts); a 4xx is treated as a deliberate rejection by the receiver and is not retried. The event survives shutdown: on SIGTERM the limiter waits for delivery instead of dropping it.

**Example payload:**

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

| Field | Description |
|-------|-------------|
| `event` | `violation_detected` on a ban; `soft_violation_detected` for a within-tolerance soft warning (`AUTO_NOTIFY_SOFT`) |
| `action_mode` | `manual` or `auto` |
| `user` | User data (user_id, username, email, telegram_id, subscription_url) |
| `violation.ips` | Active IPs with node name and last activity time |
| `violation.ip_count` | Number of unique IPs |
| `violation.device_limit` / `tolerance` / `effective_limit` | Limit, tolerance, and effective limit (`device_limit + tolerance`) |
| `violation.violation_count_24h` | Violations in the last 24 hours |
| `violation.grouping_mode` | What devices were counted by: `ip`, `subnet` or `asn` |
| `violation.device_group_count` | Final "device" count in the selected mode — this is what gets compared to the limit |
| `violation.subnet_count` / `asn_group_count` | Number of subnets / ASN groups. Present only when the mode is enabled |
| `violation.ips[].asn` / `asn_org` | Provider number and name. Present only when the MaxMind database is loaded and the ASN resolved |
| `action.auto_disable_duration_min` | Disable duration in minutes (0 = permanent) |
| `timestamp` | Detection time (ISO 8601) |
