The settings are available under `/settings` → “Actions”. Changes apply immediately and are saved in Redis. In a group chat, reply to the settings message with the suffix list.

“Match Telegram ID” also requires the same positive `telegramId` on both accounts. Turning grouping off makes new bans individual. Existing group timers keep running, and an individual ban changes the restore behavior of its own account.

To configure the defaults, set `LINKED_SUBSCRIPTIONS=true` and `LINKED_SUBSCRIPTION_SUFFIXES=_addsub,_pro` in `.env` and restart the limiter. Banning any of `tg_12345678`, `tg_12345678_addsub`, or `tg_12345678_pro` disables the active accounts in that group. This applies to automatic bans and Telegram actions. The timer or the "Enable group" button restores accounts recorded for the ban. Device limits are checked per account.

Each group ban has its own restore list. A manual ban updates the selected subscription's duration even if it is already disabled. Other previously disabled subscriptions keep their timers. If an admin enables and then disables a subscription in the panel while its timer is pending, the timer can still enable it.
