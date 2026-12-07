Some customers create a new account to get the trial again but connect from the same phone. The client app sends the device HWID to the panel, and the second account gets the same one. The limiter notices this and sends a “👥 One HWID on several accounts” alert.

Every 5 minutes the limiter makes one request for the newest HWID devices (`GET /api/hwid/devices`, newest first) and goes through the ones that appeared since the last poll. For each new device it looks up the user. If `SHARED_HWID_SQUAD_UUIDS` is set, only users in those squads are checked further, for example users in the trial squad. For them the limiter looks for the same HWID on other accounts: with an exact lookup in the panel (indexed, no `LIKE`) and in its own history in Redis. Only an account on which this device appeared earlier counts as a match, so the alert is always about the newer account. The alert goes out when at least one such account is found. Matches are searched among all users, not only in those squads, so a paying customer who took a trial on a new account shows up too.

**Why its own history.** Many bots delete a trial subscription as soon as it ends, and the panel deletes the user's devices along with the user. By the time the same phone shows up on a new account, the old one is gone from the panel. So the limiter keeps every device it has seen for `SHARED_HWID_HISTORY_DAYS` days, 30 by default (`hwid:seen:{hwid}`: account id, name and Telegram ID, when the device appeared). Older records are ignored and expire from Redis on their own. In the alert such an account is marked “🗑 deleted from the panel”. When first enabled, the limiter fills the history from the panel without alerts: it reads the devices of the last `SHARED_HWID_HISTORY_DAYS` days in pages of 1000 and stops at older ones. On a panel with 10,500 devices the last 30 days held about 3,000 devices, which took 3 requests in ~1.3 s. The same happens if the limiter has not polled the panel for more than a day, so that a downtime does not end in a burst of old alerts.

With `SHARED_HWID_HISTORY_DAYS=0` there is no history of its own: the limiter compares a new device only with accounts that still exist in the panel, and the first start is one request. Devices are remembered for 7 hours, only so they are not handled twice. If the bot deletes a trial subscription when it ends, a repeated trial cannot be found in this mode.

**What does not count as a match.**

- Accounts with the same Telegram ID as the new one. That is one bot customer with several subscriptions; on a real panel this covers more than half of the shared HWIDs. The alert says so when such accounts are hidden.
- Whitelisted users, on either side.

The alert goes to the same chat with the same buttons as the device-limit alert, and the buttons act on the new account (after a deletion, `SHARED_HWID_ACTION=remove_subscription`, there are no buttons). The alert shows:

- the new account: subscription status, when it was created, squads;
- the device and app, the HWID;
- a table of the other accounts with this HWID: status and squads, when the account was created, when the device appeared on it. A deleted account is marked “🗑 deleted from the panel”, and an account that removed this device itself is marked “device removed”.

Each pair of accounts gives one alert per 30 days (`hwid:reported:{id}`): if a pair shares several devices, say a phone and a tablet, the second one does not give a new alert. At most 20 alerts go out per poll; the rest follow on the next polls. If more than ~540 devices appeared since the last poll (for example, after a downtime shorter than a day), they are recorded in the history without alerts and a warning goes to the log, so a backlog never turns into thousands of requests in a row. If Telegram or the panel did not answer, the device is handled again on the next poll. If it still cannot be handled after 6 hours, it is recorded in the history without an alert and a warning goes to the log. This alert is not sent to the webhook. The first poll runs 90 seconds after start.

**Panel load.** One list request every 5 minutes, as fast as the panel's own “HWID Inspector” page. On top of that, the limiter looks up the user once for each new device. For a user in the watched squads it adds an exact HWID lookup and a lookup of every account found. Measured on a panel with about 10,500 devices and about 150 new ones a day:

- list request: ~0.3 s;
- filling the history on first start: 3 requests in ~1.3 s (30 days, ~3,000 devices);
- per day: about 600 light requests when every user is checked and about 480 with a single trial squad (288 of them are the list polls);
- alerts per day: 6 without a squad filter, 0 with the trial squad filter;
- history in Redis: about 0.6 MB (estimated at ~0.2 KB per device).

**A large panel.** On a panel with about 100,000 subscriptions and ~1% trials a day, the load on the panel itself stays small. This is an estimate from the measurements above, not a measurement:

- ~240,000 devices and ~3,500 new ones a day;
- about 5,500 light requests a day, roughly one every 15 s;
- a poll handles about 12 new devices with a few seconds of sequential requests.

Two things matter more:

- **The first history fill.** About 100 pages for 30 days: a few minutes of work for the panel database, once and after a downtime longer than a day.
- **Redis memory.** ~20 MB at 30 days and ~65 MB at 90. `docker-compose.yml` sets no memory limit for Valkey, so the AOF file grows with it.

Pick the retention to match how soon people come back for another trial.

**Limits.** The HWID comes from the client app. Devices are recorded only when the HWID device limit is enabled in the panel. On some platforms reinstalling the app changes the HWID, and it can be spoofed on purpose. So the alert catches those who hide nothing, and it is a reason to check the account, not proof.

It needs the `hwid-user-devices:list` scope; without it the limiter logs one warning and skips the polls.

## Action on shared HWID (`SHARED_HWID_ACTION`)

The alert can come with an action on the new account. The limiter takes it itself right before the alert is sent, and the alert has a row with the result:

| Value | What happens |
|---|---|
| `none` (or empty, the default) | alert only |
| `traffic_limit` | the new account gets the `SHARED_HWID_TRAFFIC_LIMIT_MB` traffic limit, see [below](#traffic-limit-traffic_limit) |
| `remove_subscription` | the user is deleted from the panel, see [below](#subscription-deletion-remove_subscription) |

Rules for both actions:

- `SHARED_HWID_SQUAD_UUIDS` is required, that is, a filter on the trial squad. Without it the limiter does not start and `/settings` refuses the action, because a paying customer could be hit otherwise.
- Before the action the limiter reads the user from the panel again. If the account is no longer in those squads (for example, the customer has just paid), the action is skipped, a plain alert is sent and the log gets a line.
- Accounts with the same Telegram ID and whitelisted users never count as a match (see above), so the action never touches them.
- Like the alert, the action happens once per pair of accounts.
- Previously `SHARED_HWID_TRAFFIC_LIMIT_MB` alone turned the cut on. Now traffic is not cut without `SHARED_HWID_ACTION=traffic_limit`; if the limit is set and the action is not, the limiter logs a warning at startup.

### Traffic limit (`traffic_limit`)

With `SHARED_HWID_ACTION=traffic_limit` and `SHARED_HWID_TRAFFIC_LIMIT_MB=100` the limiter itself sets a 100 MB traffic limit on the new account (`PATCH /api/users`, `trafficLimitBytes`). A repeated trial is then nearly useless, and the customer sees that the traffic has run out and can buy a subscription.

- The limit is absolute. If more has already been used, the panel moves the account to `LIMITED`. A limit below the configured one is never raised, and the alert says “left alone: the limit is already …”.
- The reset strategy (`trafficLimitStrategy`) is not changed. If the trial plan resets daily, the 100 MB are available every day.
- The previous limit is kept in `hwid:traffic:{id}` for 30 days. The “📶 Restore traffic” button in the alert puts it back and lifts `LIMITED` when the previous limit is enough. If the limit was changed in the panel or by the bot meanwhile (for example, the customer paid), the button changes nothing. The button stays in the alert after other actions.
- If the panel rejects the change, the alert still goes out, marked “could not be limited”.
- A bot that sells subscriptions does not know about the cut. On a purchase a bot usually sets the plan's limit again and adds a traffic package to the panel's current limit. Check that your bot does the same.

### Subscription deletion (`remove_subscription`)

With `SHARED_HWID_ACTION=remove_subscription` the limiter deletes the new account from the panel (`DELETE /api/users/{id}`). This **cannot be undone**: the panel deletes the user along with their devices and history, and the only way back is to create it again.

- The alert has the row “🗑 Subscription: deleted from the panel” and no buttons, since there is nothing left to act on. Such an alert shows no status and no subscription link. If the panel answers the deletion with 404, the limiter reads the user again and counts the subscription as deleted only if it is really gone.
- The subscription is not deleted when the Telegram ID of every matched account is unknown (such accounts exist only in the history filled from the panel on first start). It may be the same customer, so a plain alert with buttons comes instead, marked “not deleted: the Telegram ID of the matched accounts is unknown”.
- If the panel rejects the deletion, the alert goes out marked “could not be deleted” and with the usual buttons, so the account can be disabled by hand.
- With `SHARED_HWID_HISTORY_DAYS` above 0 the deleted account stays in the limiter's HWID history, so the next trial from the same device is found and deleted too. With `0` there is no history of its own, and the deleted account cannot be found any more.
- If the alert cannot be sent after the deletion, the limiter retries it on every poll for up to a day. The retries live in memory and are lost on restart; the deletion is always in the log with `userID` and `username`.
- A bot that sells subscriptions does not know about the deletion. Check how it behaves when the customer opens it again or tries to pay for the deleted subscription.
