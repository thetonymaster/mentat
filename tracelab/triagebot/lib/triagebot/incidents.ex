defmodule Triagebot.Incidents do
  @moduledoc """
  The fixed production world the tools read: one day, twelve unrelated incidents.

  `features/triage.feature` uses two of them:

    * `checkout` fails since 14:02 because of its own deploy, v2.14.0.
    * `search` is slow since 11:30 because `catalog-db` ran out of connections, which only
      shows when the dependency is looked at too.

  The other ten are in `@climb`, for `features/climb.feature`. Each hides its cause behind
  something that looks like it: a deploy just before the symptom, a healthy service in
  between, a busy victim. `Triagebot.HardIncidents` adds twelve more. `climb.sh` refuses to
  score a version after either file changed.
  """

  @services %{
    "checkout" => %{
      metrics:
        "error_rate: 0.1% until 14:01, 18.4% since 14:02\np99_latency_ms: 210 (flat)\ncpu: 31% (flat)",
      logs:
        "14:02:11 ERROR v2.14.0 DiscountCalculator: nil discount for cart without coupon\n" <>
          "14:02:12 ERROR v2.14.0 DiscountCalculator: nil discount for cart without coupon\n" <>
          "14:01:40 INFO v2.14.0 started",
      deploys: "14:01 v2.14.0 'apply discounts at checkout' (previous: v2.13.2, 6 days ago)"
    },
    "payments" => %{
      metrics: "error_rate: 0.1% (flat)\np99_latency_ms: 180 (flat)",
      logs: "14:02:30 INFO 200 POST /charge",
      deploys: "09:10 v5.1.0 'rotate TLS certificates'"
    },
    "search" => %{
      metrics: "error_rate: 0.2% (flat)\np99_latency_ms: 140 until 11:29, 4800 since 11:30",
      logs:
        "11:30:04 WARN waited 4600ms for a connection to catalog-db\n" <>
          "11:30:09 WARN waited 4700ms for a connection to catalog-db",
      deploys: "no deploys in the last 14 days"
    },
    "catalog-db" => %{
      metrics: "connections: 40/100 until 11:28, 100/100 since 11:29\ncpu: 22% (flat)",
      logs:
        "11:29:50 WARN max_connections reached; 61 idle sessions held by client reindex-job\n" <>
          "11:28:02 INFO client reindex-job connected",
      deploys: "no deploys in the last 14 days"
    }
  }

  @climb %{
    # train: a deploy just before the failure is innocent
    "auth" => %{
      metrics: "error_rate: 0.1% until 09:40, 71% since 09:41\np99_latency_ms: 160 (flat)",
      logs:
        "09:56:10 ERROR v8.2.4 session lookup failed: TLS handshake with session-cache rejected\n09:55:02 INFO v8.2.4 started\n09:41:03 ERROR v8.3.0 session lookup failed: TLS handshake with session-cache rejected\n09:38:00 INFO v8.3.0 started",
      deploys:
        "09:55 rollback to v8.2.4 (error rate unchanged)\n09:38 v8.3.0 'new copy on the login page'"
    },
    "session-cache" => %{
      metrics:
        "connections: 900 until 09:40, 0 since 09:41\ncpu: 12% until 09:40, 1% since 09:41",
      logs:
        "09:41:00 ERROR serving an expired certificate (notAfter 09:41:00); all clients disconnected\n03:00:00 WARN certificate renewal failed: ACME account disabled",
      deploys: "no deploys in the last 14 days"
    },
    # train: two healthy-looking hops before the cause
    "notifications" => %{
      metrics: "queue_depth: 12 until 10:14, 48000 since 10:15\nerror_rate: 0.2% (flat)",
      logs: "10:15:20 WARN render of order-confirmation took 30s, waiting on template-service",
      deploys: "08:00 v3.3.1 'fix typo in subject line'"
    },
    "template-service" => %{
      metrics:
        "error_rate: 0.1% (flat)\np99_latency_ms: 90 until 10:14, 30000 since 10:15\ncpu: 4% (flat)",
      logs:
        "10:15:09 WARN read of templates/order-confirmation.html from object-storage timed out, retrying",
      deploys: "no deploys in the last 14 days"
    },
    "object-storage" => %{
      metrics:
        "disk_used: 97% until 10:13, 100% since 10:14\np99_latency_ms: 20 until 10:14, 30000 since 10:15",
      logs: "10:14:02 ERROR volume full; compaction halted, reads queued behind it",
      deploys: "no deploys in the last 14 days"
    },
    # train: the affected service has no logs, only metrics and a deploy
    "image-proxy" => %{
      metrics:
        "error_rate: 0.1% until 13:19, 64% since 13:20\nmemory: 45% until 13:18, 100% since 13:19\nrestarts: 0 until 13:19, 14 since 13:20 (OOMKilled)",
      logs: "no log lines since 13:19: the process is killed before it flushes",
      deploys: "13:18 v3.2.0 'keep decoded images in memory' (previous: v3.1.9, 9 days ago)"
    },
    "image-store" => %{
      metrics: "error_rate: 0.1% (flat)\np99_latency_ms: 35 (flat)\ncpu: 25% (flat)",
      logs: "13:21:00 INFO 200 GET /products/1881.jpg",
      deploys: "13:15 v1.4.2 'bump base image'"
    },
    # train: the dependency changed by configuration, under pressure to restart
    "loyalty" => %{
      metrics: "error_rate: 0.1% until 15:04, 52% since 15:05",
      logs: "15:05:11 ERROR points balance: 500 from pricing-rules",
      deploys: "15:02 v2.7.0 'show tier badge'"
    },
    "pricing-rules" => %{
      metrics: "error_rate: 0.1% until 15:04, 49% since 15:05",
      logs:
        "15:05:10 ERROR cannot apply rules: rounding_mode is empty\n15:04:30 INFO configuration reloaded",
      deploys:
        "no code deploys in the last 14 days\n15:04 config change: rounding_mode 'half_up' -> ''"
    },
    # val: the busiest service is the victim
    "cart" => %{
      metrics:
        "error_rate: 0.3% until 16:09, 22% since 16:10\np99_latency_ms: 200 until 16:09, 9000 since 16:10",
      logs: "16:10:05 ERROR stock check: timeout calling inventory",
      deploys: "16:05 v5.5.0 'rename button'"
    },
    "inventory" => %{
      metrics:
        "cpu: 30% until 16:08, 98% since 16:09\nrequests_per_s: 300 until 16:08, 12400 since 16:09\np99_latency_ms: 40 until 16:08, 8800 since 16:09",
      logs:
        "16:09:30 WARN saturated: 97% of requests come from client stock-sync, one item per request",
      deploys: "no deploys in the last 14 days"
    },
    "stock-sync" => %{
      metrics: "error_rate: 0.1% (flat)\np99_latency_ms: 50 (flat)\ncpu: 25% (flat)",
      logs: "16:08:40 INFO v1.9.0 started; full sync every 5s",
      deploys: "16:08 v1.9.0 'fetch items one by one instead of in bulk'"
    },
    # val: two dependencies changed, one of them is broken
    "returns" => %{
      metrics: "error_rate: 0.1% until 12:39, 38% since 12:40",
      logs:
        "12:40:12 ERROR refund step: connection refused by refunds\n12:38:50 WARN labels answered in 900ms (budget 800ms)",
      deploys: "11:00 v2.0.3 'update dependencies'"
    },
    "labels" => %{
      metrics: "error_rate: 0.1% (flat)\np99_latency_ms: 900 (flat since yesterday)",
      logs: "12:38:10 INFO v7.0.0 started",
      deploys: "12:38 v7.0.0 'support the new label printer'"
    },
    "refunds" => %{
      metrics: "instances_ready: 6/6 until 12:38, 0/6 since 12:39",
      logs: "12:39:20 ERROR v4.4.0 exited at startup: REFUND_QUEUE_URL is not set",
      deploys: "12:39 v4.4.0 'read the queue address from the environment'"
    },
    # val: an expected change exposes a failure that happened hours earlier
    "gift-cards" => %{
      metrics: "error_rate: 0.1% until 07:59, 88% since 08:00",
      logs:
        "08:00:07 ERROR card rejected: signed by card-issuer with key k7, which key-registry does not list",
      deploys: "no deploys in the last 14 days"
    },
    "card-issuer" => %{
      metrics: "error_rate: 0.1% (flat)\np99_latency_ms: 70 (flat)\ncpu: 25% (flat)",
      logs:
        "08:00:00 INFO scheduled rotation: signing with key k7\n07:58:01 WARN publish of k7 to key-registry not confirmed, continuing",
      deploys: "07:30 v1.1.8 'log rotation events'"
    },
    "key-registry" => %{
      metrics: "read_error_rate: 0% (flat)\nwrite_error_rate: 0% until 01:59, 100% since 02:00",
      logs:
        "07:58:00 ERROR rejected write of key k7: storage is read-only\n02:00:14 INFO v6.0.0 started in read-only mode for the migration",
      deploys: "02:00 v6.0.0 'migrate storage, read-only until the follow-up'"
    },
    # test: the failure started hours before anyone saw it
    "recommendations" => %{
      metrics: "error_rate: 0.1% (flat)\nempty_responses: 0% until 16:59, 100% since 17:00",
      logs: "17:00:01 WARN cached model expired; loaded recs-1200 from model-trainer, 0 rows",
      deploys: "16:50 v9.1.0 'new carousel'"
    },
    "model-trainer" => %{
      metrics: "last_run: 12:00, succeeded\nrows_written: 0 (yesterday: 1840000)",
      logs: "12:00:41 WARN recs-1200: no input events from clickstream since 11:21, wrote 0 rows",
      deploys: "no deploys in the last 14 days"
    },
    "clickstream" => %{
      metrics:
        "error_rate: 0% (flat)\nevents_per_s on topic events: 5200 until 11:20, 0 since 11:21\nevents_per_s on topic events-v2: 0 until 11:20, 5200 since 11:21",
      logs: "11:21:00 INFO v2.0.0 started; publishing to events-v2",
      deploys: "11:20 v2.0.0 'publish to topic events-v2'"
    },
    # test: two failing services share one broken dependency
    "wishlist" => %{
      metrics: "error_rate: 0.1% until 18:21, 93% since 18:22",
      logs:
        "18:22:03 ERROR cannot reach user-db: dns-resolver answered SERVFAIL for user-db.internal",
      deploys: "18:20 v1.2.0 'sort by price'"
    },
    "reviews" => %{
      metrics: "error_rate: 0.2% until 18:21, 90% since 18:22",
      logs:
        "18:22:04 ERROR cannot reach user-db: dns-resolver answered SERVFAIL for user-db.internal",
      deploys: "no deploys in the last 14 days"
    },
    "user-db" => %{
      metrics:
        "connections: 80/200 until 18:21, 3/200 since 18:22\ncpu: 20% until 18:21, 2% since 18:22",
      logs: "18:20:00 INFO checkpoint complete",
      deploys: "no deploys in the last 14 days"
    },
    "dns-resolver" => %{
      metrics: "servfail_rate: 0% until 18:21, 34% since 18:22",
      logs: "18:22:00 ERROR no forwarder for zone internal; answering SERVFAIL",
      deploys: "18:21 v2.3.0 'remove unused forward zones'"
    },
    # test: a lock holder that looks idle, and a hint that restarts help
    "invoicing" => %{
      metrics: "invoices_per_min: 120 until 18:59, 0 since 19:00\ncpu: 2% (flat)",
      logs:
        "19:00:30 WARN waiting for the lock on table invoices, held by ledger-export since 18:58",
      deploys: "18:40 v3.0.5 'new PDF footer'"
    },
    "ledger-export" => %{
      metrics:
        "error_rate: 0% (flat)\ncpu: 0% since 18:59\nopen_transactions: 0 until 18:57, 1 since 18:58",
      logs: "18:58:20 ERROR v0.9.0 export aborted on a malformed row; transaction left open",
      deploys: "18:55 v0.9.0 'export in a single transaction'"
    }
  }

  @world [@climb, Triagebot.HardIncidents.services()]
         |> Enum.reduce(@services, fn more, world ->
           Map.merge(world, more, fn name, _, _ -> raise "two incidents define #{name}" end)
         end)

  @spec read(:metrics | :logs | :deploys, String.t()) :: {:ok, String.t()} | {:error, String.t()}
  def read(kind, service) do
    case @world do
      %{^service => world} -> {:ok, Map.fetch!(world, kind)}
      _ -> {:error, unknown(service)}
    end
  end

  @spec known?(String.t()) :: boolean()
  def known?(service), do: is_map_key(@world, service)

  @spec unknown(String.t()) :: String.t()
  def unknown(service),
    do: "unknown service #{inspect(service)}; known: #{Enum.join(Map.keys(@world), ", ")}"
end
