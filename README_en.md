<p align="center">
  <img src="assets/logo.svg" width="128" height="128" alt="Remnawave Limiter">
</p>

<h1 align="center">Remnawave Limiter</h1>

<p align="center"><b>Centralized device control for Remnawave</b></p>

<p align="center">
  <a href="https://github.com/syvlech/remnawave-limiter/releases/latest"><img src="https://img.shields.io/github/v/release/syvlech/remnawave-limiter" alt="Release"></a>
  <a href="https://github.com/syvlech/remnawave-limiter/actions/workflows/build.yml"><img src="https://github.com/syvlech/remnawave-limiter/actions/workflows/build.yml/badge.svg" alt="Build"></a>
  <a href="https://www.gnu.org/licenses/gpl-3.0"><img src="https://img.shields.io/badge/License-GPLv3-blue.svg" alt="License: GPL v3"></a>
</p>

<p align="center">
  <a href="README.md">Русский</a> · <b>English</b> · <a href="README_zh.md">简体中文</a>
</p>

<p align="center">
  <a href="https://github.com/syvlech/remnawave-limiter/wiki/Overview"><b>📖 Documentation in the Wiki</b></a>
</p>

Remnawave Limiter makes sure Remnawave panel users don't connect from more devices than they are allowed. Through the panel API it collects each user's active IPs from all nodes, compares them with the device limit (`hwidDeviceLimit`) and, on a violation, sends a Telegram alert with action buttons or disables the subscription for a while on its own.

Nothing is installed on the nodes: the limiter is a single Go binary next to the panel, with its state in Redis.

## Features

- **Device limit across all nodes** with tolerance, a violation threshold, and IP grouping by subnet or provider (ASN) against false positives
- **Manual and automatic modes**: an alert with buttons, or automatic disabling with a timed restore
- **Traffic monitoring**: spikes and persistently high traffic against the user's own usual volume
- **Shared HWID**: repeated trials from the same device
- **Linked subscriptions**: all of one customer's subscriptions are disabled and restored together
- **Managed from Telegram**: `/settings` changes parameters without a restart, plus `/stats` and a daily report
- **Webhook** with an HMAC signature, `/healthz`, JSON logs, interface in Russian, English and Chinese

## Quick start

You need Docker with Docker Compose, a **Remnawave 3.0.0+** panel with an API token, and a Telegram bot from [@BotFather](https://t.me/BotFather).

```bash
mkdir -p /opt/remnawave-limiter && cd /opt/remnawave-limiter
curl -O https://raw.githubusercontent.com/syvlech/remnawave-limiter/master/docker-compose.yml
curl -O https://raw.githubusercontent.com/syvlech/remnawave-limiter/master/.env.example
cp .env.example .env && nano .env
docker compose up -d && docker compose logs -f limiter
```

`.env` must set `REMNAWAVE_API_URL`, `REMNAWAVE_API_TOKEN`, `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` and `TELEGRAM_ADMIN_IDS`. The token scopes to grant and the version to use with a 2.x panel are on the [Installation](https://github.com/syvlech/remnawave-limiter/wiki/Installation) page.

## Documentation

Details are in the [Wiki](https://github.com/syvlech/remnawave-limiter/wiki/Overview):

| Page | What it covers |
|---|---|
| [Installation](https://github.com/syvlech/remnawave-limiter/wiki/Installation) | requirements, API token scopes, choosing a version, running and updating |
| [Configuration](https://github.com/syvlech/remnawave-limiter/wiki/Configuration) | every `.env` setting, by group |
| [Limits and violations](https://github.com/syvlech/remnawave-limiter/wiki/Limits-and-violations) | where the limit comes from, tolerance, violation threshold and cooldown |
| [Manual and auto modes](https://github.com/syvlech/remnawave-limiter/wiki/Manual-and-auto-modes) | alerts with buttons, automatic disabling and within-tolerance alerts |
| [Linked subscriptions](https://github.com/syvlech/remnawave-limiter/wiki/Linked-subscriptions) | disabling and restoring several subscriptions of one customer together |
| [Telegram bot](https://github.com/syvlech/remnawave-limiter/wiki/Telegram-bot) | commands, `/settings`, daily report, update check |
| [Webhook](https://github.com/syvlech/remnawave-limiter/wiki/Webhook) | payload format, HMAC signatures, retries |
| [Traffic monitoring](https://github.com/syvlech/remnawave-limiter/wiki/Traffic-monitoring) | spikes and persistently high traffic |
| [Shared HWID](https://github.com/syvlech/remnawave-limiter/wiki/Shared-HWID) | repeated trials from the same device and what to do about them |
| [FAQ](https://github.com/syvlech/remnawave-limiter/wiki/FAQ) | chat ID, unavailable panel, Redis, changing a user's limit |

## Support & License

[GitHub Issues](https://github.com/syvlech/remnawave-limiter/issues) · GNU GPL v3.0 — see [LICENSE](LICENSE)
