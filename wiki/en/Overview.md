<p align="center"><img src="https://raw.githubusercontent.com/syvlech/remnawave-limiter/master/assets/logo.png" width="128" height="128" alt="Remnawave Limiter"></p>

<p align="center"><a href="https://github.com/syvlech/remnawave-limiter/wiki/Home">Русский</a> · <b>English</b> · <a href="https://github.com/syvlech/remnawave-limiter/wiki/概述">简体中文</a></p>

**Remnawave Limiter** enforces per-user device limits for a Remnawave 3.0.0+ panel. Through the panel API it collects each user's active IPs from all nodes, compares them with the user's device limit (`hwidDeviceLimit`) and reacts to violations: a Telegram alert with action buttons, or a temporary automatic subscription disable. Nothing is installed on the nodes.

## Features

- **IP aggregation across all nodes** — full connection picture, compared against the individual limit + tolerance
- **Two modes:** `manual` — alert with inline buttons (drop, ban, whitelist); `auto` — auto-block with timer-based auto-restore
- **Violation threshold** — action only after N excesses within a window (protects against false positives)
- **Grouping** of IPs by subnet (`/24`) or by ASN providers — against CGNAT and sharing
- **Webhook** (JSON POST) on violations with HMAC signature
- **Statistics & reports** — `/stats` command (24h/week + top-5 violators) and a daily report to the chat
- **Update check** — once a day compares the running version with the latest GitHub release and announces a new one in the chat
- **Traffic monitoring** — compares each user's daily traffic with their own usual volume: spikes and persistently high traffic, with no per-user requests
- **Shared HWID** — an alert when a new user's device has already been seen on another account, which is how repeated trials from the same phone are found
- **Runtime settings** via `/settings` — change parameters on the fly without restart (stored in Redis)
- **Whitelist** of users and IP/CIDR, cooldown, cache, timezone selection, ru/en/zh
- **Liveness `/healthz`** (optional, via `HEALTH_ADDR`) for Docker/orchestrator healthchecks
- **Logs built for `docker compose logs -f`** — a summary line per check cycle, log level changeable at runtime, `LOG_FORMAT=json` for Loki/ELK

## Architecture

```
┌─────────────┐     ┌──────────────────┐     ┌───────────────┐
│  Remnawave  │◄────│  remnawave-      │────►│   Telegram    │
│  Panel API  │     │  limiter         │     │   Bot API     │
└─────────────┘     │  (Go binary)     │     └───────────────┘
                    │  ┌────────────┐  │
                    │  │   Redis    │  │
                    │  └────────────┘  │
                    └──────────────────┘
```

A single instance alongside the panel or on any server. No node installation needed — everything goes through the API. Docker Compose runs the service + Redis.

**Check cycle:** node list (`GET /api/nodes`) → parallel IP collection per node → aggregation per user → filter by `lastSeen` → compare against `limit + tolerance` → increment threshold counter → on threshold, react (alert or auto-block).

A failing node does not abort the cycle: the check proceeds on the remaining ones and logs a warning about incomplete data. If no node responded at all, the whole cycle is skipped — otherwise the absence of connections would read as "everyone is within their limit".

## Contents

| Page | What it covers |
|---|---|
| [Installation](Installation) | requirements, API token scopes, choosing a version, running and updating |
| [Configuration](Configuration) | every `.env` setting, by group |
| [Limits and violations](Limits-and-violations) | where the limit comes from, tolerance, violation threshold and cooldown |
| [Manual and auto modes](Manual-and-auto-modes) | alerts with buttons, automatic disabling and within-tolerance alerts |
| [Linked subscriptions](Linked-subscriptions) | disabling and restoring several subscriptions of one customer together |
| [Telegram bot](Telegram-bot) | commands, `/settings`, daily report, update check |
| [Webhook](Webhook) | payload format, HMAC signatures, retries |
| [Traffic monitoring](Traffic-monitoring) | spikes and persistently high traffic against the user's own usual volume |
| [Shared HWID](Shared-HWID) | repeated trials from the same device and what to do about them |
| [FAQ](FAQ) | chat ID, unavailable panel, Redis, changing a user's limit |
