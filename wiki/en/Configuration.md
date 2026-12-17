All settings via `.env` or environment variables. Many of them can also be changed at runtime with `/settings`, without a restart: see [Runtime settings](Telegram-bot#runtime-settings-settings).

## Remnawave panel

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `REMNAWAVE_API_URL` | **required** | Remnawave panel address |
| `REMNAWAVE_API_TOKEN` | **required** | API token (generated in the panel) |
| `REMNAWAVE_COOKIES` | — | Additional cookie auth. Format: `key=value` separated by `;` (e.g. `cf_clearance=abc; session=xyz`). For panels behind Cloudflare/WAF |
| `REMNAWAVE_HEADERS` | — | Additional HTTP headers sent with every API request. Format: `Name: Value` separated by `;` (e.g. `X-Api-Key: secret123; X-Custom-Header: value`). A `;` inside parentheses does not split headers (a User-Agent can be written as is); elsewhere escape it as `\;`. For panels behind a proxy/Cloudflare/protection |

## Telegram

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `TELEGRAM_BOT_TOKEN` | **required** | Bot token from @BotFather |
| `TELEGRAM_CHAT_ID` | **required** | Chat/channel/group ID for alerts |
| `TELEGRAM_THREAD_ID` | — | Thread/topic ID in a supergroup |
| `TELEGRAM_ADMIN_IDS` | **required** | Admin IDs (comma-separated); only they can press buttons |
| `TELEGRAM_PROXY` | — | Proxy for the Telegram API. Schemes: `http`, `https`, `socks5`, `socks5h`. Format: `scheme://[user:pass@]host:port` |

## General: language, time zone, storage, logs

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `LANGUAGE` | `ru` | Interface language: `ru`, `en` or `zh` |
| `TIMEZONE` | `UTC` | Timezone for alert timestamps (e.g. `Europe/Moscow`) |
| `REDIS_URL` | `redis://redis:6379` | Redis address |
| `LOG_LEVEL` | `info` | Log verbosity: `trace`, `debug`, `info`, `warn`, `error`. At `info` — one summary line per check cycle plus every action taken; `debug` adds the per-IP breakdown and Telegram transport details. Changeable at runtime via `/settings` |
| `LOG_FORMAT` | `text` | `text` for humans, `json` for log shippers (Loki, ELK). Restart required to change |
| `HEALTH_ADDR` | — | Address of the HTTP liveness endpoint `/healthz` (e.g. `:8080`). Empty = disabled |

## Connection check: polling, sources, exclusions

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `CHECK_INTERVAL` | `60` | Check interval (sec) |
| `ACTIVE_IP_WINDOW` | `120` | IP is active if `lastSeen` < this value (sec) |
| `USER_CACHE_TTL` | `600` | User data cache TTL (sec) |
| `IGNORED_NODE_UUIDS` | — | Node UUIDs skipped during IP collection (not in reports or decisions). For technical/test nodes |
| `IP_WHITELIST` | — | IPs and/or CIDR subnets (comma-separated) excluded from counting. Drops node/bridge/relay IPs. IPv4/IPv6. Example: `203.0.113.5,10.0.0.0/8,2001:db8::/32` |
| `WHITELIST_USER_IDS` | — | Numeric user IDs to exclude from checks (comma-separated). UUIDs used before version 4.0 do not work here |

## Device limit and tolerance

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `DEFAULT_DEVICE_LIMIT` | `0` | Limit when `hwidDeviceLimit` is unset. 0 = no limit |
| `TOLERANCE` | `0` | Fixed allowed excess over the limit. Limit 3 + tolerance 1 → reaction at 5+ |
| `TOLERANCE_MULTIPLIER` | `0` | Proportional tolerance: `TOLERANCE + floor(limit × multiplier)`. 0 disables. Allowed `0..100` |

## Device counting: subnets and ASN (MaxMind)

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `SUBNET_GROUPING` | `false` | Group IPv4 by `/SUBNET_PREFIX_V4` — counts subnets instead of IPs (reduces CGNAT false positives). IPv6 is per-IP |
| `SUBNET_PREFIX_V4` | `24` | IPv4 prefix length (8..32). 24 is standard; 16 suits mobile-heavy audiences. When `SUBNET_GROUPING=true` |
| `ASN_GROUPING` | `false` | Count unique ASN providers instead of IPs/subnets — strongest signal against sharing. An IPv4 address without an ASN counts as its own group; IPv6 addresses without an ASN are grouped by their /64 subnet. Takes priority over `SUBNET_GROUPING`. Requires the MaxMind ASN database |
| `MAXMIND_LICENSE_KEY` | — | MaxMind key. If set, the missing database is downloaded on startup + refreshed in the background. [Register](https://www.maxmind.com/en/geolite2/signup) |
| `ASN_DATABASE_PATH` | `./geoip/GeoLite2-ASN.mmdb` | Path to `GeoLite2-ASN.mmdb`. Directory is created automatically. Override only for non-standard layouts |
| `MAXMIND_UPDATE_INTERVAL` | `168h` | Auto-refresh interval (min `1h`). Only when `MAXMIND_LICENSE_KEY` is set |

## Violations and actions

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `COOLDOWN` | `300` | Cooldown between alerts per user (sec) |
| `VIOLATION_THRESHOLD` | `3` | Violations required before action. 1 = instant reaction |
| `VIOLATION_THRESHOLD_WINDOW` | `3600` | Violation counting window (sec). Must exceed `(VIOLATION_THRESHOLD − 1) × (COOLDOWN + CHECK_INTERVAL)`, otherwise the threshold is unreachable and the config is rejected |
| `ACTION_MODE` | `manual` | `manual` — alert with buttons; `auto` — auto-disable subscription |
| `AUTO_DISABLE_DURATION` | `15` | Temporary disable duration (min). 0 = permanent. In `manual` adds a button, in `auto` sets auto-restore time |
| `AUTO_NOTIFY_SOFT` | `false` | `auto` only. Excess **within tolerance** (`limit < devices <= limit+TOLERANCE`) triggers an informational alert with no ban. Ban only above `limit+TOLERANCE`. The tolerance here is the full one: `TOLERANCE + floor(limit × TOLERANCE_MULTIPLIER)` |
| `IGNORE_DURATION` | `0` | TTL of the "Ignore" button action (min). `0` = permanent. `> 0` = temporary whitelist with TTL |

## Linked subscriptions

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `LINKED_SUBSCRIPTIONS` | `false` | Apply limiter bans to subscriptions that share a base username |
| `LINKED_SUBSCRIPTION_SUFFIXES` | — | Comma-separated username suffixes, e.g. `_addsub,_pro` |
| `LINKED_SUBSCRIPTIONS_MATCH_TELEGRAM_ID` | `false` | Link subscriptions only when both have the same Telegram ID. With `false` an account is linked by its name alone: anyone who can pick a username like `<victim>_addsub` can get the victim's subscription banned, so turn it on unless usernames are assigned only by you. Whitelisted users are never disabled as linked ones |

## Reports and notices

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `DAILY_REPORT` | `true` | Daily violation report to the chat (top violators + counts). Toggleable at runtime via `/settings` |
| `DAILY_REPORT_TIME` | `21:00` | Local time to send the report (`HH:MM`, in `TIMEZONE`). Restart required to change |
| `UPDATE_CHECK` | `true` | Once a day, check GitHub for a new version and announce it in the chat, once per version. See [Update check](Telegram-bot#update-check-update_checktrue). Toggleable at runtime via `/settings` |

## Webhook

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `WEBHOOK_URL` | — | URL for webhooks on violations (POST JSON). Empty = disabled |
| `WEBHOOK_SECRET` | — | Webhook secret for the HMAC-SHA256 signatures `X-Signature` (body) and `X-Signature-V2` (`<X-Timestamp>.<body>`). See [Webhook](Webhook) (optional) |
| `WEBHOOK_SECRET_HEADER` | `true` | Whether to send the raw secret in the `X-Webhook-Secret` header. Kept for compatibility; turn it off if the receiver verifies the signature |

## Traffic monitoring

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `TRAFFIC_MONITOR` | `true` | Traffic monitoring: spikes against the user's usual volume and persistently high traffic. See [Traffic monitoring](Traffic-monitoring). Toggleable at runtime via `/settings` |
| `TRAFFIC_SPIKE_FACTOR` | `10` | How many times a day's traffic must exceed the usual volume (median of the days with traffic over 14 days) to count as a spike. `1.5..100`. Editable in `/settings` |
| `TRAFFIC_SPIKE_MIN_GB` | `150` | Minimum daily traffic for a spike, GB. Editable in `/settings` |
| `TRAFFIC_HEAVY_GB` | `200` | Daily traffic from which a day counts as heavy, GB. `0` turns the rule off. Editable in `/settings` |
| `TRAFFIC_HEAVY_DAYS` | `5` | How many heavy days out of the last 7 trigger the persistently high traffic alert (`1..7`). Editable in `/settings` |
| `TRAFFIC_IGNORED_NODE_UUIDS` | — | Comma-separated node UUIDs whose traffic is not counted (on top of `IGNORED_NODE_UUIDS`), for example nodes where heavy traffic is normal |

## Shared HWID

| Parameter | Default | Description |
|-----------|:---:|-----------|
| `SHARED_HWID_MONITOR` | `false` | Alert when a new device's HWID has already been seen on another account. See [Shared HWID](Shared-HWID). Can be toggled at runtime via `/settings` |
| `SHARED_HWID_SQUAD_UUIDS` | — | Comma-separated internal squad UUIDs: only new devices of users in these squads trigger an alert (for example, the trial squad). Matches are searched among all users. Empty means every user is checked. Restart required |
| `SHARED_HWID_HISTORY_DAYS` | `30` | How many days the limiter remembers the HWID devices it has seen (`0..365`), to find accounts already deleted from the panel. `0` means no history of its own: only accounts still in the panel are compared. See [Shared HWID](Shared-HWID). Can be changed in `/settings` |
| `SHARED_HWID_ACTION` | `none` | What the limiter does to the new account of a shared-HWID alert: `none` (or empty) — alert only, `traffic_limit` — sets the `SHARED_HWID_TRAFFIC_LIMIT_MB` traffic limit, `remove_subscription` — deletes the user from the panel. The actions work only when `SHARED_HWID_SQUAD_UUIDS` is set. See [Action on shared HWID](Shared-HWID#action-on-shared-hwid-shared_hwid_action). Can be changed in `/settings` |
| `SHARED_HWID_TRAFFIC_LIMIT_MB` | `100` | Traffic limit in MB for `SHARED_HWID_ACTION=traffic_limit`. Must be above 0 in that mode. See [Traffic limit](Shared-HWID#traffic-limit-traffic_limit). Can be changed in `/settings` |

## ASN in alerts

When the MaxMind database is available, each IP in the alert's IP list shows its provider (the “Provider” column), webhooks carry the `asn` and `asn_org` fields, and the “📡 Detected” row shows the unique ASN count (`4 IP · 3 ASN`). It never affects the limiting logic — decisions use IP/subnet/ASN counts only.
