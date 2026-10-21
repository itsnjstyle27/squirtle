# Contracts

Everything two services have to agree on lives here, and nothing else does.
Services share contracts, never code: there is no shared domain library.

| Path | What | Used for |
|---|---|---|
| `proto/squirtle/<service>/v1/` | Protobuf service definitions | Internal synchronous calls (gRPC) |
| `gen/go/` | Generated Go code (`make proto`), its own Go module | Imported by services |
| `events/` | JSON Schemas: the envelope plus one file per event and version | Kafka messages |

## Events

Every Kafka message value is an [envelope](events/envelope.v1.schema.json):

```json
{
  "event_id": "0192f1a8-7c2e-7b4a-9f00-1a2b3c4d5e6f",
  "event_type": "OrderCreated",
  "version": 1,
  "occurred_at": "2026-10-21T10:15:00Z",
  "correlation_id": "0192f1a8-7c2e-7b4a-9f00-000000000001",
  "payload": { "order_id": "…" }
}
```

Kafka headers carry `event_id`, `event_type`, and the W3C `traceparent` /
`baggage` so a consumer's span joins the producer's trace.

### Naming and versioning rules

- Event names are past-tense facts (`StockReserved`), never commands.
- Payload schemas live in `events/<EventType>.v<N>.schema.json`.
- **Additive changes** (a new optional field) keep the version. Consumers must
  ignore fields they do not know.
- **Breaking changes** (removing or renaming a field, changing a type or its
  meaning) need a new version. The producer publishes both versions until every
  consumer has moved over.
- Consumers ignore event types they do not handle, so new events never break
  existing consumers.

### Topics and partition keys

| Topic | Producer | Partition key |
|---|---|---|
| `order.events` | order | `order_id` |
| `inventory.events` | inventory | `store_id` |
| `payment.events` | payment | `order_id` |
| `fulfilment.events` | fulfilment | `order_id` |
| `dlq.events` | any consumer | original key |

The key decides the partition, and Kafka only orders messages within a
partition. All events for one order therefore arrive in order, and so do all
stock changes for one store.
