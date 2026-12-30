defmodule Triagebot.HardIncidents do
  @moduledoc """
  Twelve incidents for the `hard-*` splits of `climb.sh`, used by `features/climb_hard.feature`.

  In `Triagebot.Incidents` every log is a line or two and the last one names the cause. Here
  the decisive lines sit among a day of routine ones, and each incident adds one difficulty:
  an error that blames the wrong service, clocks in different zones, numbers with no comment
  on them, a chain in which nothing reports an error, or names that differ by two digits.

  The noise is computed from the service name, so every run reads the same text.
  """

  @routine 70
  @no_deploys "no deploys in the last 14 days"

  @spec services() :: %{
          String.t() => %{metrics: String.t(), logs: String.t(), deploys: String.t()}
        }
  def services, do: Map.new(train() ++ val() ++ test())

  defp train do
    [
      # wrong_blame: the error names payment-gateway, which never receives the requests.
      service("web-shop",
        metrics: "error_rate: 0.2% until 10:01, 34% since 10:02\ncpu: 35% (flat)",
        noise: [
          "INFO 200 GET /basket/{n} in {n}ms",
          "INFO session {h} renewed",
          "WARN slow render of /offers: {n}ms"
        ],
        logs: [
          "10:02:07 ERROR pay: payment-gateway unavailable (503 after 2ms)",
          "10:02:09 ERROR pay: payment-gateway unavailable (503 after 1ms)",
          "10:02:09 INFO response headers: server=mesh-proxy, x-upstream=none",
          "10:31:44 ERROR pay: payment-gateway unavailable (503 after 2ms)",
          "12:10:02 ERROR pay: payment-gateway unavailable (503 after 1ms)"
        ],
        deploys: "09:20 v12.4.0 'larger product photos'"
      ),
      service("payment-gateway",
        metrics:
          "error_rate: 0.1% (flat)\nrequests_per_s: 140 until 10:01, 22 since 10:02\np99_latency_ms: 310 (flat)",
        noise: [
          "INFO 200 POST /charge from mobile-app in {n}ms",
          "INFO settled batch {h}",
          "WARN acquirer answered in {n}ms, retrying once"
        ],
        logs: ["10:05:00 WARN traffic from web-shop is below the usual range"],
        deploys: "09:58 v8.0.1 'rotate acquirer credentials'"
      ),
      service("mesh-proxy",
        metrics:
          "error_rate: 0.1% until 10:01, 6% since 10:02\ncpu: 18% (flat)\nroutes: 212 until 10:01, 211 since",
        noise: [
          "INFO reloaded endpoints of {n} services",
          "INFO mTLS certificate {h} renewed",
          "WARN outlier ejection: 1 host of catalog-{n}"
        ],
        logs: [
          "10:01:52 INFO applied route table r-8812 (1 removed: web-shop -> payment-gateway)",
          "10:01:52 INFO route table r-8811 archived"
        ],
        deploys: "10:01 route table r-8812 'clean up unused routes'"
      ),

      # time_zones: the deploy that matches the clock on the wall happened five hours later.
      service("reports",
        metrics: "error_rate: 0% until 09:29Z, 61% since 09:30Z",
        zone: "Z",
        noise: [
          "INFO built report {h} in {n}ms",
          "INFO cache hit for tenant {n}",
          "WARN tenant {n} has no logo, using the default"
        ],
        logs: [
          "09:30:11 ERROR cannot decode batch from warehouse with schema id 77: field region_id missing",
          "09:30:12 ERROR cannot decode batch from warehouse with schema id 77: field region_id missing",
          "09:30:12 INFO schema id 77 resolved by schema-registry"
        ],
        deploys: @no_deploys
      ),
      service("warehouse",
        metrics: "error_rate: 0% (flat)\nrows_per_min: 81000 (flat)",
        zone: "-05:00",
        noise: [
          "INFO sent batch {h} with schema id 77 to reports",
          "INFO vacuumed partition {n}",
          "WARN partition {n} is skewed"
        ],
        logs: [
          "09:28:10 INFO v4.0.0 started",
          "09:28:12 INFO writing with schema id 77, unchanged"
        ],
        deploys: "09:28-05:00 v4.0.0 'new region columns'"
      ),
      service("schema-registry",
        metrics: "error_rate: 0% (flat)\nlookups_per_s: 900 (flat)",
        zone: "-05:00",
        noise: [
          "INFO lookup of schema id {n}",
          "INFO compacted subject {h}",
          "WARN client without a version header"
        ],
        logs: [
          "04:28:31 INFO v3.1.0 started",
          "04:28:40 INFO imported 412 schemas; ids reassigned in import order",
          "04:28:41 INFO schema id 77 now refers to subject returns.rows"
        ],
        deploys: "04:28-05:00 v3.1.0 'move to the new storage backend'"
      ),

      # early_onset: the numbers start to move before the deploy that everyone suspects.
      service("site-search",
        metrics:
          "p99_latency_ms by 10 min: 12:20=180 12:30=240 12:40=410 12:50=790 13:00=1900 13:10=4200 13:20=4300\ncpu: 40% (flat)",
        noise: [
          "INFO query {h} took {n}ms",
          "INFO warmed {n} popular queries",
          "WARN synonym list has {n} duplicates"
        ],
        logs: [
          "12:58:20 INFO v21.0.0 started",
          "13:00:40 WARN request budget spent: ranking {n}ms, flag lookup 1740ms",
          "13:11:02 WARN request budget spent: ranking 88ms, flag lookup 4010ms (feature-flags)"
        ],
        deploys: "12:58 v21.0.0 'new ranking model' (previous: v20.8.3, 12 days ago)"
      ),
      service("feature-flags",
        metrics:
          "p99_latency_ms by 10 min: 12:20=4 12:30=60 12:40=230 12:50=600 13:00=1700 13:10=4000 13:20=4100\nsnapshot_mb by 10 min: 12:20=4 12:30=38 12:40=120 12:50=260 13:00=410 13:10=410",
        noise: [
          "INFO evaluated {n} flags for client {h}",
          "INFO snapshot served to {n} clients",
          "WARN flag old-checkout-{n} has no owner"
        ],
        logs: [
          "12:29:50 INFO segment import from audience-builder: 14 segments",
          "12:39:50 INFO segment import from audience-builder: 61200 segments",
          "12:49:50 INFO segment import from audience-builder: 148000 segments"
        ],
        deploys: "11:50 v5.2.2 'dark mode for the admin page'"
      ),
      service("audience-builder",
        metrics: "error_rate: 0% (flat)\ncpu: 22% (flat)",
        noise: [
          "INFO built audience {h} with {n} members",
          "INFO export finished in {n}ms",
          "WARN audience {n} is empty"
        ],
        logs: [
          "12:27:05 INFO v2.6.0 started",
          "12:29:49 INFO export mode: one segment per member"
        ],
        deploys: "12:27 v2.6.0 'finer segments'"
      ),

      # false_report: the request itself claims that the database is down.
      service("orders",
        metrics:
          "error_rate: 0.1% until 10:51, 47% since 10:52\ndb_pool_in_use: 6/20 until 10:44, rising to 20/20 at 10:52, 20/20 since",
        noise: [
          "INFO order {n} accepted",
          "INFO order {n} packed",
          "WARN address of order {n} was corrected"
        ],
        logs: [
          "10:44:12 INFO v6.2.0 started",
          "10:52:03 ERROR cannot get a connection to orders-db: timed out after 5000ms",
          "10:52:04 ERROR cannot get a connection to orders-db: timed out after 5000ms",
          "10:52:30 WARN pool dump: 20 of 20 connections held by task loyalty-sync, idle in transaction, oldest 460s",
          "10:53:30 WARN pool dump: 20 of 20 connections held by task loyalty-sync, idle in transaction, oldest 520s"
        ],
        deploys: "10:44 v6.2.0 'run loyalty-sync inside the order service'"
      ),
      service("orders-db",
        metrics:
          "connections: 26/400 until 10:44, 40/400 since 10:52\ncpu: 19% until 10:51, 6% since 10:52\nreplication_lag_s: 0 (flat)",
        noise: [
          "INFO checkpoint complete, {n} buffers",
          "INFO autovacuum of table t_{n}",
          "WARN query {h} took {n}ms"
        ],
        logs: [
          "10:40:00 WARN replica orders-db-2 restarted for maintenance",
          "10:41:10 INFO replica orders-db-2 in sync"
        ],
        deploys: "10:38 minor upgrade of replica orders-db-2"
      )
    ]
  end

  defp val do
    [
      # innocent_rollbacks: two suspects were rolled back and nothing changed.
      service("video-player",
        metrics: "rebuffer_ratio: 0.4% until 15:18, 19% since 15:19",
        noise: [
          "INFO session {h} started in {n}ms",
          "INFO bitrate raised to {n}k",
          "WARN client {h} uses an old codec"
        ],
        logs: [
          "15:19:40 WARN segments are slow from cdn-edge: 2900ms",
          "15:41:10 WARN segments are slow from cdn-edge: 3100ms"
        ],
        deploys: @no_deploys
      ),
      service("cdn-edge",
        metrics: "p99_latency_ms: 45 until 15:18, 3000 since 15:19\nhit_ratio: 91% (flat)",
        noise: [
          "INFO served {n} segments",
          "INFO purged {h}",
          "WARN POP {n} is near its traffic limit"
        ],
        logs: [
          "15:18:02 INFO v33.1.0 started",
          "15:20:15 WARN misses are slow: origin-shield answered in 2880ms",
          "15:39:30 INFO rolled back to v33.0.4",
          "15:42:15 WARN misses are slow: origin-shield answered in 2950ms"
        ],
        deploys: "15:39 rollback to v33.0.4\n15:18 v33.1.0 'HTTP/3 by default'"
      ),
      service("origin-shield",
        metrics:
          "p99_latency_ms: 60 until 15:17, 2900 since 15:18\nhit_ratio: 96% until 15:17, 3% since 15:18",
        noise: [
          "INFO fetched {h} from transcoder",
          "INFO evicted {n} objects",
          "WARN object {h} has no etag"
        ],
        logs: [
          "15:17:32 INFO settings edited on the host by an operator: ttl_s 3600 -> 0",
          "15:17:33 INFO settings reloaded"
        ],
        deploys: @no_deploys
      ),
      service("transcoder",
        metrics: "queue: 14 until 15:18, 900 since 15:19\ncpu: 35% until 15:18, 97% since 15:19",
        noise: [
          "INFO packaged segment {h}",
          "INFO job {n} finished",
          "WARN input {h} has variable frame rate"
        ],
        logs: [
          "15:16:50 INFO v9.9.0 started",
          "15:21:00 WARN saturated: {n} repackaging requests per second from origin-shield",
          "15:45:20 INFO rolled back to v9.8.7",
          "15:50:00 WARN saturated: 2100 repackaging requests per second from origin-shield"
        ],
        deploys: "15:45 rollback to v9.8.7\n15:16 v9.9.0 'faster presets'"
      ),

      # by_address: the noisy client is known by its address only, and two addresses look alike.
      service("chat",
        metrics: "messages_lost: 0% until 11:09, 17% since 11:10",
        noise: [
          "INFO room {n} opened",
          "INFO delivered {n} messages",
          "WARN user {h} reconnected {n} times"
        ],
        logs: ["11:10:08 ERROR message buffer missing in chat-cache: evicted before delivery"],
        deploys: "10:30 v14.1.0 'animated stickers'"
      ),
      service("chat-cache",
        metrics:
          "memory: 58% until 11:08, 100% since 11:09\nevictions_per_s: 0 until 11:09, 8100 since 11:10",
        noise: [
          "INFO client {h} connected",
          "INFO saved snapshot {h}",
          "WARN slow command from 10.4.7.12: {n}ms"
        ],
        logs: [
          "11:08:00 INFO clients allowed: chat, presence, leaderboard",
          "11:09:15 WARN memory by writer: 10.4.7.19 81%, 10.4.7.12 11%, 10.4.7.91 4%"
        ],
        deploys: @no_deploys
      ),
      service("presence",
        metrics: "error_rate: 0.1% (flat)\nwrites_per_s: 400 until 11:07, 520 since 11:08",
        noise: [
          "INFO {n} users online in region {n}",
          "INFO heartbeat {h}",
          "WARN user {h} has {n} devices"
        ],
        logs: [
          "11:07:40 INFO v7.3.0 started on 10.4.7.91",
          "11:07:41 INFO writing heartbeats to chat-cache"
        ],
        deploys: "11:07 v7.3.0 'show typing state'"
      ),
      service("leaderboard",
        metrics: "error_rate: 0% (flat)\ncpu: 20% (flat)",
        noise: [
          "INFO ranked {n} players",
          "INFO season {n} archived",
          "WARN player {h} has a negative score"
        ],
        logs: [
          "11:05:12 INFO v3.0.0 started on 10.4.7.19",
          "11:08:30 INFO history mode: keeping every score, no expiry"
        ],
        deploys: "11:05 v3.0.0 'score history'"
      ),

      # remapped_shard: the shard number must be read with the map that was in force.
      service("profile",
        metrics: "error_rate: 0.1% until 08:29, 24% since 08:30",
        noise: [
          "INFO loaded user {n} from shard 1",
          "INFO loaded user {n} from shard 0",
          "INFO saved avatar {h}"
        ],
        logs: [
          "01:00:00 INFO shard map v18: 0=user-store-a 1=user-store-b 2=user-store-c 3=user-store-d",
          "08:10:00 INFO shard map v19: 0=user-store-a 1=user-store-b 2=user-store-d 3=user-store-c",
          "08:30:14 ERROR read from shard 3 failed: input/output error",
          "08:30:15 ERROR read from shard 3 failed: input/output error"
        ],
        deploys: "08:10 shard map v19 'balance load'"
      ),
      service("user-store-c",
        metrics:
          "reads_per_s: 800 (flat)\ncpu: 24% (flat)\ndisk_reallocated_sectors: 0 until 08:28, 5120 since 08:29",
        noise: [
          "INFO compacted level {n}",
          "INFO flushed memtable {h}",
          "WARN compaction is {n} files behind"
        ],
        logs: ["08:29:41 WARN block checksum mismatch, {n} blocks unreadable on /dev/sdb"],
        deploys: @no_deploys
      ),
      service("user-store-d",
        metrics: "reads_per_s: 800 (flat)\ncpu: 24% until 08:24, 71% since 08:25",
        noise: [
          "INFO compacted level {n}",
          "INFO flushed memtable {h}",
          "WARN compaction is {n} files behind"
        ],
        logs: [
          "08:25:02 INFO v2.2.0 started",
          "08:25:30 WARN rebuilding bloom filters, reads may be slower"
        ],
        deploys: "08:25 v2.2.0 'new bloom filters'"
      ),

      # silent_chain: every service reports success, and only the counts are wrong.
      service("digest",
        metrics: "error_rate: 0% (flat)\nemails_sent: 41210 today, 120400 yesterday",
        noise: [
          "INFO sent digest to user {n}",
          "INFO rendered template {h}",
          "WARN user {n} has no display name"
        ],
        logs: [
          "06:00:00 INFO run started",
          "06:02:10 INFO audience-api returned 41210 users, all sent"
        ],
        deploys: "05:40 v4.8.0 'shorter subject lines'"
      ),
      service("audience-api",
        metrics: "error_rate: 0% (flat)\np99_latency_ms: 85 (flat)",
        noise: [
          "INFO 200 GET /segments/{n}",
          "INFO page {n} served",
          "WARN client {h} asked for {n} rows, capped"
        ],
        logs: ["06:00:02 INFO query subscribed=true on user-index matched 41210 documents"],
        deploys: @no_deploys
      ),
      service("user-index",
        metrics:
          "query_error_rate: 0% (flat)\ndocuments behind alias users: 352000 until 05:51, 119800 since 05:52",
        noise: [
          "INFO merged segment {h}",
          "INFO refreshed in {n}ms",
          "WARN query without a routing key"
        ],
        logs: [
          "05:52:08 INFO alias users moved from users-1217 to users-1218 at the request of index-loader"
        ],
        deploys: "04:15 v8.11.2 'security patch'"
      ),
      service("index-loader",
        metrics: "last_run: 05:30, exit status 0\ncpu: 10% (flat)",
        noise: [
          "INFO loaded chunk {h}",
          "INFO {n} rows normalised",
          "WARN row {n} has an unknown country"
        ],
        logs: [
          "05:30:00 INFO v1.7.0 building users-1218",
          "05:52:07 INFO source cursor closed by peer after 119800 of 352000 rows",
          "05:52:08 INFO alias switched, done"
        ],
        deploys: "yesterday 18:00 v1.7.0 'always switch the alias at the end'"
      )
    ]
  end

  defp test do
    [
      # louder_neighbour: one dependency is loud and old news, the other quiet and on time.
      service("tickets",
        metrics: "p99_latency_ms: 220 until 17:29, 6100 since 17:30\nerror_rate: 0.4% (flat)",
        noise: [
          "INFO ticket {n} updated",
          "INFO ticket {n} assigned",
          "WARN ticket {n} has {n} watchers"
        ],
        logs: [
          "17:05:10 ERROR thumbnail from attachments failed, showing a placeholder",
          "17:20:44 ERROR thumbnail from attachments failed, showing a placeholder",
          "17:31:02 INFO request 5c1e took 6050ms: authz 5890ms, db 40ms, attachments 12ms",
          "17:44:19 ERROR thumbnail from attachments failed, showing a placeholder"
        ],
        deploys: "17:10 v30.2.0 'keyboard shortcuts'"
      ),
      service("attachments",
        metrics: "error_rate: 0.2% until 17:04, 55% since 17:05",
        noise: [
          "INFO stored file {h}",
          "INFO scanned file {h}",
          "ERROR thumbnail of {h} failed: unsupported format"
        ],
        logs: [
          "17:04:30 INFO v6.0.0 started",
          "17:05:01 ERROR thumbnail worker crashed, {n} in queue"
        ],
        deploys: "17:04 v6.0.0 'new thumbnail library'"
      ),
      service("authz",
        metrics: "p99_latency_ms: 12 until 17:28, 5900 since 17:29\nerror_rate: 0% (flat)",
        noise: [
          "INFO allowed {h}",
          "INFO denied {h}",
          "WARN token {h} expires in {n}s"
        ],
        logs: ["17:29:40 INFO decision took 5870ms, of which policy-store 5860ms"],
        deploys: "16:55 v11.0.3 'log decision time'"
      ),
      service("policy-store",
        metrics:
          "cpu: 14% until 17:27, 100% since 17:28\nrows_read_per_s: 9000 until 17:27, 31000000 since 17:28",
        noise: [
          "INFO policy {n} saved",
          "INFO snapshot {h} written",
          "WARN policy {n} is never used"
        ],
        logs: ["17:28:03 INFO migration 0092 applied: dropped index policies_by_subject"],
        deploys: "17:28 migration 0092 'remove indexes reported as unused'"
      ),

      # partial_data: a lookup answers without an error, but half of its data is missing.
      service("fraud-check",
        metrics: "rejected: 1.1% until 11:59, 23% since 12:00\nerror_rate: 0% (flat)",
        noise: [
          "INFO order {n} approved, score 0.{n}",
          "INFO rules refreshed ({n})",
          "WARN order {n} has a new device"
        ],
        logs: [
          "12:00:21 INFO order 88121 rejected, score 0.97: country unknown (geo-ip)",
          "12:00:25 INFO order 88127 rejected, score 0.96: country unknown (geo-ip)"
        ],
        deploys: "11:45 v17.0.0 'stricter threshold for new devices'"
      ),
      service("geo-ip",
        metrics: "error_rate: 0% (flat)\nunknown_answers: 0.3% until 11:58, 38% since 11:59",
        noise: [
          "INFO lookup {h} in {n}us",
          "INFO {n} lookups served",
          "WARN private address in a lookup"
        ],
        logs: [
          "11:59:00 INFO loaded geo-1218 from artifact-store: ipv4 3900112 rows, ipv6 0 rows",
          "11:59:01 INFO released geo-1211"
        ],
        deploys: "11:30 v2.4.4 'faster start'"
      ),
      service("artifact-store",
        metrics: "error_rate: 0% (flat)\nthroughput: flat",
        noise: [
          "INFO 200 GET /models/{h}",
          "INFO 201 PUT /builds/{n}",
          "WARN object {h} is not referenced"
        ],
        logs: ["11:50:10 INFO 201 PUT /geo/geo-1218 from geo-data-builder, checksum verified"],
        deploys: "11:48 v6.6.0 'verify checksums on upload'"
      ),
      service("geo-data-builder",
        metrics: "last_run: 11:40, exit status 0",
        noise: [
          "INFO parsed block {n}",
          "INFO merged range {h}",
          "WARN range {h} overlaps"
        ],
        logs: [
          "11:40:00 INFO v5.0.0 building geo-1218",
          "11:41:12 INFO source ipv6 skipped: not in the new source list",
          "11:49:58 INFO geo-1218 complete"
        ],
        deploys: "11:35 v5.0.0 'source list moved to a file'"
      ),

      # shared_quota: several tenants share a quota, and the one that deployed last is innocent.
      service("uploads",
        metrics: "error_rate: 0.1% until 13:59, 42% since 14:00",
        noise: [
          "INFO stored {h}",
          "INFO resumed upload {h}",
          "WARN upload {h} was slow: {n}ms"
        ],
        logs: [
          "14:00:06 ERROR blob-gateway answered 429",
          "14:00:07 ERROR blob-gateway answered 429"
        ],
        deploys: "13:30 v10.5.0 'show remaining time'"
      ),
      service("blob-gateway",
        metrics: "rejected_429: 0% until 13:59, 39% since 14:00\ncpu: 33% (flat)",
        noise: [
          "INFO 200 PUT bucket-{n}",
          "INFO 200 GET bucket-{n}",
          "WARN bucket-{n} has no lifecycle rule"
        ],
        logs: [
          "14:00:05 WARN quota group shared-7 is over 5000 requests/s (members: uploads, thumbnailer, backup-agent)"
        ],
        deploys: "12:40 v4.1.0 'new access log format'"
      ),
      service("thumbnailer",
        metrics:
          "blob_requests_per_s: 40 until 13:56, 55 since 13:57\nerror_rate: 0% until 13:59, 40% since 14:00",
        noise: [
          "INFO made thumbnail {h}",
          "INFO queue length {n}",
          "WARN image {h} is very large"
        ],
        logs: ["13:57:10 INFO v8.8.0 started", "14:00:06 ERROR blob-gateway answered 429"],
        deploys: "13:57 v8.8.0 'two sizes per image'"
      ),
      service("backup-agent",
        metrics:
          "blob_requests_per_s: 3 until 13:58, 5200 since 13:59\nerror_rate: 0% until 13:59, 41% since 14:00",
        noise: [
          "INFO verified backup {h}",
          "INFO pruned {n} old backups",
          "WARN backup {h} is older than {n} days"
        ],
        logs: [
          "09:15:00 INFO v3.3.0 started",
          "13:59:00 INFO daily full backup started, chunk size 64KB"
        ],
        deploys: "09:15 v3.3.0 'smaller chunks, run at 13:59'"
      ),

      # poison_producer: the consumer reports the error, and its producers are known by id.
      service("ledger",
        metrics: "staleness_s: 3 until 19:09, growing since 19:10\nerror_rate: 0% (flat)",
        noise: [
          "INFO balance of account {n} read",
          "INFO statement {h} exported",
          "WARN account {n} has no owner"
        ],
        logs: ["19:12:00 WARN entries stop at 19:09: no newer entries from ledger-stream"],
        deploys: @no_deploys
      ),
      service("ledger-stream",
        metrics:
          "lag: 0 until 19:09, growing since 19:10 (partition 4 only)\nrestarts: 0 until 19:09, 31 since 19:10",
        noise: [
          "INFO committed offset {n} on partition 1",
          "INFO committed offset {n} on partition 2",
          "WARN rebalance took {n}ms"
        ],
        logs: [
          "18:00:00 INFO producers: 7f3a=tax-service 7f8a=invoice-service 7fa3=payroll",
          "19:10:04 ERROR partition 4 offset 99120 from producer 7f3a: cannot parse amount, consumer stopped",
          "19:10:34 ERROR partition 4 offset 99120 from producer 7f3a: cannot parse amount, consumer stopped"
        ],
        deploys: "no deploys in the last 40 days"
      ),
      service("invoice-service",
        metrics: "error_rate: 0.1% (flat)\nevents_per_s: 12 (flat)",
        noise: [
          "INFO invoice {n} issued",
          "INFO event for invoice {n} published",
          "WARN invoice {n} has no tax code"
        ],
        logs: ["19:08:30 INFO v22.1.0 started"],
        deploys: "19:08 v22.1.0 'amounts with three decimals on the PDF'"
      ),
      service("tax-service",
        metrics: "error_rate: 0% (flat)\nevents_per_s: 4 (flat)",
        noise: [
          "INFO tax for order {n} computed",
          "INFO rate table {h} loaded",
          "WARN region {n} has no reduced rate"
        ],
        logs: [
          "19:02:11 INFO v6.5.0 started",
          "19:10:03 INFO first event in the new locale published: amount \"12,50\""
        ],
        deploys: "19:02 v6.5.0 'use the customer locale'"
      ),
      service("payroll",
        metrics: "error_rate: 0% (flat)\nevents_per_s: 0.1 (flat)",
        noise: [
          "INFO payslip {h} created",
          "INFO employee {n} updated",
          "WARN employee {n} has no bank account"
        ],
        logs: [],
        deploys: @no_deploys
      )
    ]
  end

  defp service(name, fields) do
    zone = Keyword.get(fields, :zone, "")

    logs =
      (fields[:logs] ++ routine(name, fields[:noise]))
      |> Enum.sort(:desc)
      |> Enum.with_index(fn line, i ->
        <<time::binary-size(8), text::binary>> = line
        time <> zone <> fill(text, {name, :line, i})
      end)
      |> Enum.join("\n")

    {name, %{metrics: fields[:metrics], logs: logs, deploys: fields[:deploys]}}
  end

  # @routine lines spread over the day, from 00:00 to 20:00.
  defp routine(name, templates) do
    for i <- 0..(@routine - 1) do
      second = div(72_000 * i, @routine) + pick({name, i}, 900)
      template = Enum.at(templates, pick({name, i, :template}, length(templates)))
      Time.to_iso8601(Time.from_seconds_after_midnight(second)) <> " " <> template
    end
  end

  defp fill(text, seed) do
    text
    |> String.replace("{h}", fn _ ->
      pick({seed, text}, 0xFFFFFF) |> Integer.to_string(16) |> String.downcase()
    end)
    |> String.replace("{n}", fn _ -> Integer.to_string(pick({seed, text, :n}, 900) + 10) end)
  end

  defp pick(seed, range), do: :erlang.phash2(seed, range)
end
