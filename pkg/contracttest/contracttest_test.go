package contracttest

import (
	"fmt"
	"testing"
)

// recorder captures failures instead of failing the real test.
type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Helper()                   {}
func (r *recorder) Errorf(f string, a ...any) { r.failures = append(r.failures, fmt.Sprintf(f, a...)) }

func (r *recorder) Fatalf(f string, a ...any) { r.failures = append(r.failures, fmt.Sprintf(f, a...)) }
func (r *recorder) Fatal(a ...any)            { r.failures = append(r.failures, fmt.Sprint(a...)) }

// TestRejectsBrokenPayloads proves the checker can fail: a wrong enum, a
// missing field and a non-UUID must all be reported.
func TestRejectsBrokenPayloads(t *testing.T) {
	cases := map[string]any{
		"bad enum": map[string]any{
			"order_id": "0192f1a8-7c2e-7b4a-9f00-1a2b3c4d5e6f", "user_id": "0192f1a8-7c2e-7b4a-9f00-1a2b3c4d5e6f",
			"store_id": "s", "reason": "x", "previous_status": "PAID", "final_status": "DELIVERED",
		},
		"missing reason": map[string]any{
			"order_id": "0192f1a8-7c2e-7b4a-9f00-1a2b3c4d5e6f", "user_id": "0192f1a8-7c2e-7b4a-9f00-1a2b3c4d5e6f",
			"store_id": "s", "previous_status": "PAID", "final_status": "CANCELLED",
		},
		"order_id not a uuid": map[string]any{
			"order_id": "123", "user_id": "0192f1a8-7c2e-7b4a-9f00-1a2b3c4d5e6f",
			"store_id": "s", "reason": "x", "previous_status": "PAID", "final_status": "CANCELLED",
		},
	}
	for name, payload := range cases {
		r := &recorder{TB: t}
		ValidateEvent(r, "OrderCancelled", 1, payload)
		if len(r.failures) == 0 {
			t.Errorf("%s: invalid payload accepted", name)
		}
	}
}
