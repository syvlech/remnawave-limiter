机器人的所有消息均为 Telegram **富消息**（Bot API 10.3，`sendRichMessage`）：支持标题、表格、折叠区块、按阅读者时区显示的时间（`tg-time`），以及消息内部的彩色按钮。如果 Telegram 拒绝富消息格式，消息仍会以带内联按钮的纯文本发送。需要支持富消息的 Telegram 客户端才能显示。

## 命令

仅对 `TELEGRAM_ADMIN_IDS` 中的管理员开放。启动时自动注册到机器人的命令菜单。

| 命令 | 功能 |
|---------|------------|
| `/settings` | 交互式运行时设置菜单。即时修改安全参数（无需重启）；数值保存在 Redis 中，重启后仍保留。详见下方“运行时设置”章节 |
| `/stats` | 违规统计：最近 24 小时及一周的次数 + 最近一周违规最多的前 5 名用户。“🔄 刷新”按钮会原地更新报告 |

## 运行时设置（`/settings`）

配置来源优先级：**Redis 覆盖值 > `.env` / 环境变量 > 默认值**。更改即时生效（例如，`CHECK_INTERVAL` 会重新创建定时器）。结构性和敏感参数（API URL/令牌、所有 `TELEGRAM_*`、`REDIS_URL`、`TIMEZONE`、`LANGUAGE`、`WEBHOOK_*`、`IP_WHITELIST`、`IGNORED_NODE_UUIDS`、`MAXMIND_*`、`DAILY_REPORT_TIME`、`HEALTH_ADDR`、`LOG_FORMAT`、`REMNAWAVE_COOKIES`、`REMNAWAVE_HEADERS`、`WHITELIST_USER_IDS`、`ASN_DATABASE_PATH`、`TRAFFIC_IGNORED_NODE_UUIDS`、`SHARED_HWID_SQUAD_UUIDS`）**只能**通过修改 `.env` 并重启来更改。“♻️ 重置为 .env 配置”按钮（针对单个参数）和“♻️ 全部重置为 .env 配置”按钮（需确认）可移除覆盖值。

菜单在同一条消息中运行，并原地更新：

- **主界面**——按类别列出所有参数的表格（🎯 检测、🛡 处理方式、⏳ 阈值与冷却、🌐 分组、📈 流量、🔁 共用 HWID、🧰 服务）；♻️ 标记在机器人中修改过的值。
- **分类界面**——显示数值、各参数的说明及按钮：开关只需点击一次即可切换（开启时显示绿色），其他参数则打开编辑界面。
- **编辑界面**——显示当前值、来源（`.env` 或机器人）、变量名、快捷预设（分钟以便于阅读的形式显示，`0` = “永久”），也可通过消息输入自定义值。校验错误显示在同一界面，可以立即重新输入。

## 每日报告（`DAILY_REPORT=true`）

每天在 `DAILY_REPORT_TIME`（`TIMEZONE` 时区的本地时间），机器人向聊天发送与 `/stats` 相同的报告（24 小时/一周违规次数 + 前 5 名）。仅统计达到 `VIOLATION_THRESHOLD` 阈值后实际触发的违规；容差范围内告警不计入统计。`DAILY_REPORT` 可通过 `/settings` 在运行时切换，`DAILY_REPORT_TIME` 仅能通过重启修改。

启用流量监控（`TRAFFIC_MONITOR=true`）时，报告中会有“📈 持续高流量”部分。其中列出最近 7 个已结算日中至少有 `TRAFFIC_HEAVY_DAYS` 天流量达到 `TRAFFIC_HEAVY_GB` 的用户，按一周流量从高到低排列，并显示这样的天数和 7 天总流量。最多显示 10 名用户，白名单中的用户不显示。针对这类用户的单独告警至少间隔 7 天，但报告中每天都能看到他们。

## 检查更新（`UPDATE_CHECK=true`）

启动一分钟后，以及此后每天一次，limiter 会获取 GitHub 仓库的最新发布版本（`api.github.com`，无需令牌）。如果它比当前运行的版本新，机器人会向聊天发送当前版本、新版本、更新命令，以及打开发布页面的“📝 更新内容”按钮。每个版本只通知一次：最近通知过的版本保存在 Redis（`update:notified`）中，因此重启不会重复通知。草稿和预发布版本不计入。网络错误和 GitHub 请求频率限制只会记录到日志（`warn`）。请求直接发出；如果设置了 `HTTPS_PROXY`，则经由该代理。如需关闭，请设置 `UPDATE_CHECK=false`，或在 `/settings` →“🧰 服务”中关闭。
