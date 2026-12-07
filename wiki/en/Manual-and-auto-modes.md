## Manual mode (`ACTION_MODE=manual`)

On excess the bot sends an alert with buttons:

```
⚠️ Device limit exceeded
┌──────────────────────┬──────────────────────┐
│ 👤 User              │ username123          │
│ 🔗 Subscription      │ open                 │
│ 👥 Squad             │ Germany              │
│ 📊 Limit             │ 3                    │
│ 📡 Detected          │ 5 IP · 2 ASN         │
│ 🚦 Over limit        │ +2                   │
│ 📈 Violations in 24h │ 3                    │
│ 🕐 Time              │ Sat, 11/29 04:15     │  ← in the reader's time zone
└──────────────────────┴──────────────────────┘
▾ 📍 IP addresses (5)
  IP          Provider       Node
  10.0.1.10   Hetzner        node-1
  10.0.3.30   Cloudflare     node-2
▸ 📥 Subscription requests (24 in 3 h)
▸ 📱 HWID devices (2)

[🔄 Drop connections]
[🔒 Disable permanently] [🔒 Disable for 10 min]  ← the second one if AUTO_DISABLE_DURATION > 0
[🔇 Ignore for 15 min]                            ← if IGNORE_DURATION > 0, otherwise "🔇 Ignore"
```

“👥 Squad” lists the subscription's internal squads (`activeInternalSquads`) from the same `GET /api/users/{id}` request, so the panel gets no extra calls. With several squads the row is called “Squads” and shows up to five names. A subscription without squads has no such row. Traffic alerts carry the same row.

**Sharing evidence.** The alert's main table has two summary rows, and two collapsed blocks with the details follow the IP list:

- “📥 Subscription requests” — the last 24 subscription requests from the panel, grouped by IP: provider, apps (Happ, v2rayNG, browser…) and how many times. 🟢 marks an IP that is connected right now. Summary row: `9 IP · 4 ASN · apps: 4`.
- “📱 HWID devices” — the devices the panel registered for the user: model, OS, app and last activity. Summary row: `2 / 3` (devices / limit).

One phone that switches between Wi-Fi and LTE requests the subscription with one app from two or three networks. A link handed to friends shows many networks and different apps. More IPs than the limit with HWID devices within the limit suggests exported keys. The data is requested only when an alert is sent (two parallel requests, at most 8 s) and needs the `users:subscription-request-history` and `hwid-user-devices:list-by-user` scopes. Without them, on an older panel, or with request history turned off (`SERVICE_DISABLE_SRH_RECORDS`), the alert arrives without these blocks and a warning is logged once. The HWID block is empty when the panel's HWID limit is off.

After a button is pressed the alert keeps its content, the buttons disappear and a summary is added at the bottom: what was done, by whom and when. After a subscription is disabled an "🔓 Enable subscription" button remains, so the action can be undone. If the alert cannot be edited (deleted, too old, or the edit was rejected), the result is posted as a separate reply to the alert.

The duration of "Disable for N min" and "Ignore for N min" is stored in the button itself when the alert is sent: changing `AUTO_DISABLE_DURATION`/`IGNORE_DURATION` via `/settings` does not change what already-sent buttons do. "Disable permanently" and "Enable subscription" cancel a scheduled auto-restore, so an old timer cannot re-enable the user.

| Button | Action |
|--------|--------|
| Drop connections | Reset active user connections via API |
| Disable permanently | Permanently deactivate the subscription |
| Disable for N min | Temporary deactivation with auto-restore (when `AUTO_DISABLE_DURATION > 0`) |
| Ignore | Add to whitelist: temporary if `IGNORE_DURATION > 0`, otherwise permanent |

## Automatic mode (`ACTION_MODE=auto`)

The subscription is disabled automatically; the bot sends an informational alert with an "Enable subscription" button. With `AUTO_DISABLE_DURATION > 0`, the subscription is restored by timer, and the alert shows when that will happen.

**Within-tolerance alerts (`AUTO_NOTIFY_SOFT=true`).** When you want to ban only on a noticeable excess (`TOLERANCE`) but still know about users who already crossed the HWID limit:

| Device count | Action |
|--------------|--------|
| `devices <= limit` | silence |
| `limit < devices <= limit+TOLERANCE` | 🔔 informational alert, **no ban** (with "Drop connections" and "Ignore" buttons) |
| `devices > limit+TOLERANCE` | 🔒 ban + alert |

Soft warnings use a separate cooldown (`cooldown:soft:`), do **not** increment the 24h violation counter, are **not** counted toward `VIOLATION_THRESHOLD`, and send a webhook with the `soft_violation_detected` event.
