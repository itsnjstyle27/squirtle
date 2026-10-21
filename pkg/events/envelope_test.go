package events

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/itsnjstyle27/squirtle/pkg/correlation"
)

type orderCreated struct {
	OrderID string `json:"order_id"`
	Total   int64  `json:"total_paise"`
}

func TestNewAndDecode(t *testing.T) {
	ctx := correlation.WithID(context.Background(), "corr-42")
	env, err := New(ctx, "OrderCreated", 1, orderCreated{OrderID: "o-1", Total: 12900})
	if err != nil {
		t.Fatal(err)
	}
	if env.CorrelationID != "corr-42" || env.Version != 1 || env.OccurredAt.Location().String() != "UTC" {
		t.Fatalf("unexpected envelope: %+v", env)
	}

	b, _ := json.Marshal(env)
	var back Envelope
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	var p orderCreated
	if err := back.Decode(&p); err != nil || p.OrderID != "o-1" || p.Total != 12900 {
		t.Fatalf("decode: %+v, %v", p, err)
	}
}

func TestNewWithoutCorrelationFallsBackToEventID(t *testing.T) {
	env, err := New(context.Background(), "StockReleased", 1, map[string]string{"store_id": "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if env.CorrelationID != env.EventID {
		t.Fatalf("correlation %q, event %q", env.CorrelationID, env.EventID)
	}
}

func TestValidate(t *testing.T) {
	if err := (Envelope{}).Validate(); err == nil {
		t.Fatal("empty envelope should be invalid")
	}
}
