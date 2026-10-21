#!/usr/bin/env python3
"""Generates deploy/grafana/dashboards/services.json (Squirtle / Services).

Panels are declared compactly below; run `python scripts/gen_dashboard.py`
after editing. Metric names are what the OTel collector's Prometheus exporter
produces from the services' OTLP metrics.
"""

import json
from pathlib import Path

OUT = Path(__file__).resolve().parent.parent / "deploy/grafana/dashboards/services.json"
DS = {"type": "prometheus", "uid": "prometheus"}

panels = []
next_id = 1
y = 0


def add(kind, title, targets, w, h, x, unit="short", desc="", **extra):
    global next_id
    p = {
        "id": next_id,
        "type": kind,
        "title": title,
        "description": desc,
        "datasource": DS,
        "gridPos": {"h": h, "w": w, "x": x, "y": y},
        "targets": [{"refId": chr(65 + i), "expr": e, "legendFormat": l} for i, (e, l) in enumerate(targets)],
        "fieldConfig": {"defaults": {"unit": unit, "custom": {"lineWidth": 2, "fillOpacity": 8, "showPoints": "never"}}, "overrides": []},
        "options": {"legend": {"displayMode": "list", "placement": "bottom"}, "tooltip": {"mode": "multi", "sort": "desc"}},
    }
    if kind == "stat":
        p["options"] = {"reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False}, "colorMode": "value", "graphMode": "area", "textMode": "auto"}
        p["fieldConfig"]["defaults"].pop("custom")
    if kind == "bargauge":
        p["options"] = {"reduceOptions": {"calcs": ["lastNotNull"], "fields": "", "values": False}, "orientation": "horizontal", "displayMode": "gradient", "showUnfilled": True}
        p["fieldConfig"]["defaults"].pop("custom")
    for k, v in extra.items():
        if k == "thresholds":
            p["fieldConfig"]["defaults"]["thresholds"] = {"mode": "absolute", "steps": v}
            p["fieldConfig"]["defaults"]["color"] = {"mode": "thresholds"}
        elif k == "mappings":
            p["fieldConfig"]["defaults"]["mappings"] = v
        else:
            p[k] = v
    panels.append(p)
    next_id += 1


def row(title):
    global y, next_id
    panels.append({"id": next_id, "type": "row", "title": title, "collapsed": False, "gridPos": {"h": 1, "w": 24, "x": 0, "y": y}, "panels": []})
    next_id += 1
    y += 1


GREEN, AMBER, RED = "green", "orange", "red"
http_rate = 'rate(http_server_request_duration_seconds_count{service_name=~"$service"}[$__rate_interval])'

# --- headline ---------------------------------------------------------------
add("stat", "Requests / s", [(f"sum({http_rate})", "")], 4, 4, 0, "reqps")
add("stat", "5xx error rate", [(f'sum(rate(http_server_request_duration_seconds_count{{service_name=~"$service",http_response_status_code=~"5.."}}[$__rate_interval])) / clamp_min(sum({http_rate}), 1e-9)', "")],
    4, 4, 4, "percentunit", thresholds=[{"color": GREEN, "value": None}, {"color": AMBER, "value": 0.01}, {"color": RED, "value": 0.05}])
add("stat", "Active holds", [("sum(inventory_holds_active)", "")], 4, 4, 8, desc="Stock currently reserved for unpaid or unpacked orders.")
add("stat", "Stuck holds", [("sum(inventory_holds_stuck)", "")], 4, 4, 12,
    desc="ACTIVE holds past TTL + 30s. Should always be 0: the sweeper releases them.", thresholds=[{"color": GREEN, "value": None}, {"color": RED, "value": 1}])
add("stat", "Max consumer lag", [("max(redpanda_kafka_consumer_group_lag_max)", "")], 4, 4, 16, thresholds=[{"color": GREEN, "value": None}, {"color": AMBER, "value": 100}, {"color": RED, "value": 1000}])
add("stat", "Payment breaker", [("max(payment_breaker_state)", "")], 4, 4, 20,
    mappings=[{"type": "value", "options": {"0": {"text": "closed", "color": GREEN}, "1": {"text": "half-open", "color": AMBER}, "2": {"text": "OPEN", "color": RED}}}],
    thresholds=[{"color": GREEN, "value": None}, {"color": AMBER, "value": 1}, {"color": RED, "value": 2}])
y += 4

# --- traffic ------------------------------------------------------------------
row("Traffic and latency")
add("timeseries", "HTTP requests / s by service", [(f"sum by (service_name) ({http_rate})", "{{service_name}}")], 12, 8, 0, "reqps")
add("timeseries", "gRPC calls / s by service", [('sum by (service_name) (rate(rpc_server_call_duration_seconds_count{service_name=~"$service"}[$__rate_interval]))', "{{service_name}}")], 12, 8, 12, "reqps")
y += 8
for i, q in enumerate(["0.50", "0.95", "0.99"]):
    add("timeseries", f"HTTP p{int(float(q) * 100)} latency by service",
        [(f'histogram_quantile({q}, sum by (le, service_name) (rate(http_server_request_duration_seconds_bucket{{service_name=~"$service"}}[$__rate_interval])))', "{{service_name}}")],
        8, 8, i * 8, "s")
y += 8
add("timeseries", "gRPC p95 latency by service",
    [('histogram_quantile(0.95, sum by (le, service_name) (rate(rpc_server_call_duration_seconds_bucket{service_name=~"$service"}[$__rate_interval])))', "{{service_name}}")], 12, 8, 0, "s")
add("timeseries", "Postgres query p95 by service",
    [('histogram_quantile(0.95, sum by (le, service_name) (rate(db_client_operation_duration_seconds_bucket{service_name=~"$service"}[$__rate_interval])))', "{{service_name}}")], 12, 8, 12, "s")
y += 8

# --- messaging ----------------------------------------------------------------
row("Events")
add("timeseries", "Kafka consumer lag by group", [("max by (redpanda_group) (redpanda_kafka_consumer_group_lag_max)", "{{redpanda_group}}")], 12, 8, 0,
    desc="Messages a group is behind on its worst partition (Redpanda public metrics).")
add("timeseries", "Consumed messages / s by outcome", [("sum by (consumer_group, outcome) (rate(messaging_consumer_outcomes_total[$__rate_interval]))", "{{consumer_group}} {{outcome}}")], 12, 8, 12,
    desc="ok, retry, dead_lettered. Anything dead-lettered shows up in the ops console's DLQ table.")
y += 8
add("timeseries", "Outbox backlog by service", [("sum by (service_name) (outbox_pending)", "{{service_name}}")], 8, 8, 0,
    desc="Committed events not yet published. A growing line means the broker or relay is down.")
add("timeseries", "Oldest unpublished event age", [("max by (service_name) (outbox_oldest_pending_age_seconds)", "{{service_name}}")], 8, 8, 8, "s")
add("timeseries", "Events published / s", [("sum by (service_name) (rate(outbox_published_total[$__rate_interval]))", "{{service_name}}")], 8, 8, 16)
y += 8

# --- saga ---------------------------------------------------------------------
row("Checkout saga")
add("bargauge", "Orders by state", [("sum by (status) (orders_by_status)", "{{status}}")], 8, 10, 0)
add("timeseries", "Saga tasks by result", [("sum by (kind, result) (rate(saga_tasks_total[$__rate_interval]))", "{{kind}} {{result}}")], 8, 10, 8,
    desc="retry spikes while a dependency (payment, inventory) is down; the breaker keeps them cheap.")
add("timeseries", "Saga tasks pending · active holds", [("sum(saga_tasks_pending)", "saga tasks pending"), ("sum(inventory_holds_active)", "active holds")], 8, 10, 16)
y += 10
add("timeseries", "Payment webhooks by result", [("sum by (result) (rate(payment_webhooks_total[$__rate_interval]))", "{{result}}")], 8, 8, 0,
    desc="Every webhook is delivered twice on purpose; 'duplicate' should match 'applied'.")
add("timeseries", "Reservations by outcome", [("sum by (outcome) (rate(inventory_reservations_total[$__rate_interval]))", "{{outcome}}")], 8, 8, 8)
add("timeseries", "Gateway rejections by reason", [("sum by (reason) (rate(gateway_requests_rejected_total[$__rate_interval]))", "{{reason}}")], 8, 8, 16)
y += 8

dashboard = {
    "uid": "squirtle-services",
    "title": "Squirtle / Services",
    "description": "RPS, latency, errors, event flow and saga health for every service.",
    "tags": ["squirtle", "services"],
    "timezone": "browser",
    "schemaVersion": 41,
    "version": 1,
    "editable": False,
    "graphTooltip": 1,
    "refresh": "10s",
    "time": {"from": "now-30m", "to": "now"},
    "templating": {"list": [{
        "name": "service", "label": "Service", "type": "query", "datasource": DS,
        "query": {"query": "label_values(http_server_request_duration_seconds_count, service_name)", "refId": "svc"},
        "definition": "label_values(http_server_request_duration_seconds_count, service_name)",
        "includeAll": True, "multi": True, "allValue": ".*", "refresh": 2,
        "current": {"selected": True, "text": ["All"], "value": ["$__all"]},
    }]},
    "annotations": {"list": []},
    "links": [{"title": "Platform", "type": "link", "url": "/d/squirtle-platform"}, {"title": "Jaeger", "type": "link", "url": "http://localhost:16686", "targetBlank": True}],
    "panels": panels,
}
OUT.write_text(json.dumps(dashboard, indent=2) + "\n", encoding="utf-8", newline="\n")
print(f"wrote {OUT.relative_to(OUT.parent.parent.parent.parent)} ({len(panels)} panels)")
