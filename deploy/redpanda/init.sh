#!/usr/bin/env bash
# Configures the single-node Redpanda cluster and creates every topic.
# Idempotent: safe to run on each `make up`.
set -euo pipefail

# Topics are part of the contract, so they are created here on purpose rather
# than appearing whenever a producer happens to mistype a name.
rpk cluster config set auto_create_topics_enabled false

# Expose per-group consumer lag on /public_metrics for the Grafana dashboard.
rpk cluster config set enable_consumer_group_metrics '["group","partition","consumer_lag"]' \
  || echo "warning: consumer lag metrics not supported by this Redpanda version"

create_topic() {
  local topic=$1 partitions=$2
  shift 2
  if rpk topic describe "${topic}" >/dev/null 2>&1; then
    echo "topic ${topic}: exists"
  else
    rpk topic create "${topic}" --partitions "${partitions}" --replicas 1 "$@"
  fi
}

# Domain event streams. Partition key: order_id, except inventory (store_id).
create_topic order.events      6
create_topic inventory.events  6
create_topic payment.events    6
create_topic fulfilment.events 6 --topic-config retention.ms=86400000   # rider pings are chatty: keep 1 day

# Dead letters from every consumer group; kept 30 days for inspection/replay.
create_topic dlq.events        1 --topic-config retention.ms=2592000000

rpk topic list
