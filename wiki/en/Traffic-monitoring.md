The limiter compares each user's daily traffic with that user's own usual volume and reports two situations:

- **Spike.** In a day the user used `TRAFFIC_SPIKE_FACTOR` times their usual volume and at least `TRAFFIC_SPIKE_MIN_GB`. The usual volume is the median traffic of those of the previous 14 days when the user actually used the subscription, so a single odd day barely moves it. A day without traffic is missing data, not zero traffic. So until there are 5 such days (a new subscription, a return after a break), the user gets no spike alerts. This surfaces a hijacked account or the start of sharing or reselling.
- **Persistently high traffic.** At least `TRAFFIC_HEAVY_DAYS` of the last 7 days with `TRAFFIC_HEAVY_GB` or more, and the latest day is heavy too. This surfaces seedboxes and resellers: their usual volume is already high, so there is no spike.

The alert goes to the same chat with the same buttons as the device-limit alert. It shows the day's traffic, the usual volume and how many times it was exceeded, the three busiest nodes, device-limit violations this week and a 14-day chart. Monitoring only notifies and never disables anyone itself. Whitelisted users are skipped. A repeat spike alert for the same user comes no sooner than 3 days later, a repeat persistently-high alert no sooner than 7 days. The daily report (`DAILY_REPORT=true`) shows such users every day in its “📈 Persistently high traffic” section.

**Example.** `ivan`'s usual volume is 6 GB a day (14-day median). Every 30 minutes the limiter fetches today's traffic for all nodes in one request and adds it up per user:

- at 09:00 `ivan` has 60 GB (DE-1 40 + NL-1 20): that is ×10, but less than 150 GB, so no alert;
- at 11:30 `ivan` has 180 GB: more than max(10 × 6, 150) = 150 GB, and “📈 Unusual traffic” arrives with ×30.

`petr` usually uses 15 GB and downloaded 130 GB today. That is ×8.7, below ×10, so no alert: for a heavy user it is a one-off large download. Over the last 7 days `seedbox` used 240, 190, 280, 260, 220, 300, 250 GB. Its usual volume is itself about 250 GB, so there is no spike. But 6 of the 7 days exceed 200 GB, and “📈 Persistently high traffic” arrives after the day rolls over.

**Days and history.** The panel counts days in UTC. After the day rolls over, the limiter requests the finished day once in full, writes the totals to its own history in Redis (16 days, every user with at least 100 MB on a node) and checks them against both rules. On first start it loads the last 14 days from the panel right away (14 requests), so spikes are detected from the first poll. If the panel does not keep old history, spike detection starts after 5 days.

**Nodes.** The request covers every panel node except `IGNORED_NODE_UUIDS` and `TRAFFIC_IGNORED_NODE_UUIDS` (for example, nodes where heavy traffic is normal). Disabled nodes are counted too, since they may have had traffic today. The number of nodes does not affect the cost: the panel stores rows only where the user actually was. If a user can reach 20 of 100 nodes, they have at most 20 rows a day.

The panel applies the threshold to each node and user pair, not to the user's total across nodes. So during the day the limiter asks with a per-node threshold of one tenth of `TRAFFIC_SPIKE_MIN_GB` (15 GB for 150 GB), which still catches someone who spread their traffic evenly over 10 nodes. When a day is closed the threshold is 100 MB per node: someone who spread 200 GB over 16 nodes (12.5 GB on each) is invisible during the day but is found after the rollover. On a real panel a user goes through about 5 nodes a day on average.

**Panel load.** About 49 statistics requests a day (48 during the day and one at night) whatever the number of subscriptions, plus a light node-list request before each poll. There are no per-user requests. Each request reads only one day of rows through the primary key of `nodes_user_usage_history`. Measured on a panel with 25 nodes and about 2,500 active users a day:

- the daytime request takes 0.4 s and 34 KB;
- the nightly one takes 1.4 s and 420 KB;
- the first start with the 14-day backfill takes about 5 s;
- the history in Redis takes about 3 MB.

With 50,000 subscriptions (about 10 times as many active users) expect 1–4 s for the daytime request, 5–15 s and about 4 MB for the nightly one, and about 30 MB of history.

**Why these defaults.** They are based on measurements on the same panel. Its median daily traffic is 3.5 GB, and 99% of users stay under 34 GB. With ×5 and 30 GB a spike would fire about 9 times a day, with ×10 and 100 GB about 1.3 times. Those are real anomalies: 185 GB against a usual 6 GB, 105 GB against 2.6 GB. The “100 GB on 5 of 7 days” rule fired on one user in a week, who used 1.1 TB a day. The number of alerts grows with the number of users, so the defaults leave a margin: 150 GB for a spike and 200 GB for persistently high traffic. On a small panel they can be lowered to 100 GB. The panel itself tracks traffic limits of plans (`BANDWIDTH_USAGE_NOTIFICATIONS_THRESHOLD`).

It needs the `bandwidth-stats:node-usage` scope; without it the limiter logs one warning and skips the polls. If user traffic records are turned off in the panel (`SERVICE_DISABLE_USER_USAGE_RECORDS=true`), there is no data, and the limiter warns about it.
