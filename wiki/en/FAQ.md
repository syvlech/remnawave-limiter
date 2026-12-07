## How to find my Telegram Chat ID?

Add [@userinfobot](https://t.me/userinfobot) and send `/start`. For a group/channel — [@getidsbot](https://t.me/getidsbot).

## What if the panel API is unavailable?

The service logs an error, skips the cycle, and retries after `CHECK_INTERVAL`. API requests retry up to 3 times with jittered exponential backoff; 429 and 408 are retried too, and the panel's `Retry-After` header is honoured. A cycle does not count as successful when no node could be polled, when the panel has no active node at all, or when no user could be checked (Redis or the user request is unavailable) — `/healthz` will surface the problem.

## Can I use Redis from Remnawave?

You can, but it's not recommended — the project runs its own Redis. For an existing one, set `REDIS_URL`.

## How to change a user's limit?

Via the `hwidDeviceLimit` field in the user's subscription settings in the Remnawave panel.
