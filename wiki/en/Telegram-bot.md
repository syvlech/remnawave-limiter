Every bot message is a Telegram **rich message** (Bot API 10.3, `sendRichMessage`): headings, tables, collapsible blocks, times shown in the reader's time zone (`tg-time`) and colored buttons inside the message itself. If Telegram rejects the rich markup, the message is still delivered as plain text with inline buttons. Rich messages need a Telegram client that supports them.

## Commands

Available to admins from `TELEGRAM_ADMIN_IDS` only. Registered in the bot's command menu automatically on startup.

| Command | What it does |
|---------|--------------|
| `/settings` | Interactive runtime-settings menu. Changes safe parameters on the fly (no restart); values are stored in Redis and survive restarts. See the "Runtime settings" section below |
| `/stats` | Violation statistics: counts for the last 24 hours and last week + top-5 violators of the week. The "🔄 Refresh" button redraws the report in place |

## Runtime settings (`/settings`)

Source priority: **Redis override > `.env` / environment > defaults**. Changes apply on the fly (e.g. `CHECK_INTERVAL` resets the ticker). Structural and secret keys (API URL/token, all `TELEGRAM_*`, `REDIS_URL`, `TIMEZONE`, `LANGUAGE`, `WEBHOOK_*`, `IP_WHITELIST`, `IGNORED_NODE_UUIDS`, `MAXMIND_*`, `DAILY_REPORT_TIME`, `HEALTH_ADDR`, `LOG_FORMAT`, `REMNAWAVE_COOKIES`, `REMNAWAVE_HEADERS`, `WHITELIST_USER_IDS`, `ASN_DATABASE_PATH`, `TRAFFIC_IGNORED_NODE_UUIDS`, `SHARED_HWID_SQUAD_UUIDS`) require an `.env` change + restart. "Reset to .env" (per key, or all with a confirmation) removes the override.

The menu lives in a single message that is redrawn in place:

- **Main screen** — a table of every setting grouped by section (🎯 Detection, 🛡 Actions, ⏳ Thresholds and cooldowns, 🌐 Grouping, 📈 Traffic, 🔁 Shared HWID, 🧰 Service); ♻️ marks values changed in the bot.
- **Section** — values, a hint for each setting and buttons: flags toggle with one tap (enabled ones are green), the rest open the edit screen.
- **Edit screen** — current value, its source (`.env` or the bot), the variable name, quick presets (minutes are shown in readable form, `0` = "forever") and typing your own value as a message. A validation error is shown on the same screen and you can retry right away.

## Daily report (`DAILY_REPORT=true`)

Once a day at `DAILY_REPORT_TIME` (local time in `TIMEZONE`) the bot posts the same report as `/stats` (24h/week counts + top-5) to the chat. Only real post-threshold violations (`VIOLATION_THRESHOLD`) are counted; soft warnings are excluded from statistics. `DAILY_REPORT` is toggleable at runtime via `/settings`; `DAILY_REPORT_TIME` requires a restart.

With traffic monitoring on (`TRAFFIC_MONITOR=true`), the report has a “📈 Persistently high traffic” section. It lists users who had at least `TRAFFIC_HEAVY_DAYS` days of `TRAFFIC_HEAVY_GB` or more in the last 7 closed days, sorted by weekly traffic, with the number of such days and the 7-day total. Up to 10 users are shown and whitelisted users are skipped. A separate alert for such a user comes no more than once every 7 days, but the report shows them every day.

## Update check (`UPDATE_CHECK=true`)

A minute after start and then once a day the limiter fetches the latest release of the GitHub repository (`api.github.com`, no token). If it is newer than the running version, the bot posts the current and new versions, the update command and a “📝 What's new” button that opens the release page. Each version is announced once: the last announced version is kept in Redis (`update:notified`), so restarts do not repeat the notice. Drafts and pre-releases are ignored. Network errors and GitHub rate limits are only logged (`warn`). The request goes out directly, or through `HTTPS_PROXY` when it is set. Turn it off with `UPDATE_CHECK=false` or in `/settings` → “🧰 Service”.
