## Requirements

- Docker and Docker Compose
- **Remnawave 3.0.0+** with an API token (scopes `connections:*`, `users:*` and `nodes:read`; for the HWID block in alerts and the shared HWID search also `hwid-user-devices:read`, for traffic monitoring `bandwidth-stats:node-usage`)
- Telegram bot ([@BotFather](https://t.me/BotFather))

### Minimal scope set

If you want the token to hold only what limiter actually calls:

| Scope | Endpoint | Why |
|---|---|---|
| `nodes:list` | `GET /api/nodes` | list of nodes to poll — without it the cycle never starts |
| `connections:by-node` | `POST /api/connections/by-node/{nodeUuid}` | starts IP collection on a node |
| `connections:by-node-result` | `GET /api/connections/by-node/{jobId}` | collection result |
| `users:by-id` | `GET /api/users/{id}` | device limit, user data and internal squads |
| `users:by-username` | `GET /api/users/by-username/{username}` | find linked subscriptions when `LINKED_SUBSCRIPTIONS=true` |
| `users:disable` | `POST /api/users/{id}/actions/disable` | disabling the subscription |
| `users:enable` | `POST /api/users/{id}/actions/enable` | the "Enable" button and timed restore |
| `connections:drop` | `POST /api/connections/drop` | only the "Drop connections" button: `manual` mode alerts, soft warnings (`AUTO_NOTIFY_SOFT`) and traffic alerts |
| `users:subscription-request-history` | `GET /api/users/{id}/subscription-request-history` | the "Subscription requests" block in alerts; optional |
| `hwid-user-devices:list-by-user` | `GET /api/hwid/devices/{userId}` | the "HWID devices" block in alerts; optional |
| `bandwidth-stats:node-usage` | `POST /api/bandwidth-stats/nodes/usage` | traffic monitoring (`TRAFFIC_MONITOR`); optional |
| `hwid-user-devices:list` | `GET /api/hwid/devices` | shared HWID search (`SHARED_HWID_MONITOR`); optional |
| part of `users:*` | `PATCH /api/users` | traffic limit on a shared HWID (`SHARED_HWID_ACTION=traffic_limit`) and the “Restore traffic” button; optional |
| part of `users:*` | `DELETE /api/users/{id}` | subscription deletion on a shared HWID (`SHARED_HWID_ACTION=remove_subscription`); optional |

Read access is enough for nodes: `nodes:*` would also grant write access (restarting and disabling nodes, editing profiles and inbounds), which limiter does not need.

## Which limiter version to use

| Remnawave panel version | limiter version |
|---|---|
| **3.0.0 and newer** | **4.0.0+** — current, `latest` tag |
| below 3.0.0 (the 2.x line) | [3.0.0](https://github.com/syvlech/remnawave-limiter/releases/tag/3.0.0) — last release supporting 2.x panels |

The versions are not interchangeable: Remnawave 3.0.0 renamed the `ip-control` module to `connections` and identifies users by a numeric `id` instead of `uuid`, removing the old endpoints. So limiter 4.0.0+ does not work with a 2.x panel, and limiter 3.0.0 does not work with a 3.x one.

If your panel is not upgraded yet, pin the image to the 3.0.0 release in `docker-compose.yml`:

```yaml
image: ghcr.io/syvlech/remnawave-limiter:b422f43
```

`b422f43` is the 3.0.0 release commit. There is no dedicated `3.0.0` image tag in ghcr: CI only builds semver tags for `v*` refs, while the release is tagged `3.0.0` without the prefix.

## Installing with Docker Compose

```bash
mkdir -p /opt/remnawave-limiter && cd /opt/remnawave-limiter

curl -O https://raw.githubusercontent.com/syvlech/remnawave-limiter/master/docker-compose.yml
curl -O https://raw.githubusercontent.com/syvlech/remnawave-limiter/master/.env.example

cp .env.example .env && nano .env
```

Required parameters in `.env`:

```bash
REMNAWAVE_API_URL=https://panel.example.com
REMNAWAVE_API_TOKEN=your-api-token-here
TELEGRAM_BOT_TOKEN=123456:ABC-DEF1234ghIkl-zyx57W2v1u123ew11X
TELEGRAM_CHAT_ID=-1001234567890
TELEGRAM_ADMIN_IDS=123456789
LANGUAGE=en
```

Start, logs, and update:

```bash
docker compose pull && docker compose up -d   # start / update
docker compose logs -f limiter                # verify
```

All other settings are described on the [Configuration](Configuration) page.
