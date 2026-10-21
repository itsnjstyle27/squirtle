package domain

import (
	"errors"
	"testing"
)

// legal is the expected transition table, written out independently of the
// implementation so a change to either one fails this test.
var legal = map[[2]Status]bool{
	{Created, StockReserved}: true,
	{Created, Cancelled}:     true,

	{StockReserved, PaymentPending}: true,
	{StockReserved, PaymentFailed}:  true,
	{StockReserved, Cancelled}:      true,

	{PaymentPending, Paid}:          true,
	{PaymentPending, PaymentFailed}: true,
	{PaymentPending, Cancelled}:     true,

	{Paid, Picking}:   true,
	{Paid, Cancelled}: true,

	{Picking, Packed}:    true,
	{Picking, Cancelled}: true,

	{Packed, RiderAssigned}:         true,
	{RiderAssigned, OutForDelivery}: true,
	{OutForDelivery, Delivered}:     true,
}

// TestEveryTransition checks all 121 (from, to) pairs: each legal transition
// is allowed and every other pair is rejected with ErrIllegalTransition.
func TestEveryTransition(t *testing.T) {
	count := 0
	for _, from := range AllStatuses {
		for _, to := range AllStatuses {
			count++
			want := legal[[2]Status{from, to}]
			if got := CanTransition(from, to); got != want {
				t.Errorf("CanTransition(%s, %s) = %v, want %v", from, to, got, want)
			}
			err := CheckTransition(from, to)
			if want && err != nil {
				t.Errorf("CheckTransition(%s, %s) = %v, want nil", from, to, err)
			}
			if !want && !errors.Is(err, ErrIllegalTransition) {
				t.Errorf("CheckTransition(%s, %s) = %v, want ErrIllegalTransition", from, to, err)
			}
		}
	}
	if count != len(AllStatuses)*len(AllStatuses) || count != 121 {
		t.Fatalf("checked %d pairs", count)
	}
}

func TestTerminalStates(t *testing.T) {
	for _, s := range AllStatuses {
		want := s == Delivered || s == PaymentFailed || s == Cancelled
		if s.IsTerminal() != want {
			t.Errorf("%s.IsTerminal() = %v", s, s.IsTerminal())
		}
	}
}

func TestUserCancellableOnlyBeforePacked(t *testing.T) {
	want := map[Status]bool{Created: true, StockReserved: true, PaymentPending: true, Paid: true, Picking: true}
	for _, s := range AllStatuses {
		if s.UserCancellable() != want[s] {
			t.Errorf("%s.UserCancellable() = %v", s, s.UserCancellable())
		}
	}
}

func TestHappyPathIsReachable(t *testing.T) {
	path := []Status{Created, StockReserved, PaymentPending, Paid, Picking, Packed, RiderAssigned, OutForDelivery, Delivered}
	for i := 1; i < len(path); i++ {
		if err := CheckTransition(path[i-1], path[i]); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeliveryFee(t *testing.T) {
	cases := map[int64]int64{0: DeliveryFee, 19899: DeliveryFee, 19900: 0, 50000: 0}
	for sub, want := range cases {
		if got := DeliveryFeeFor(sub); got != want {
			t.Errorf("DeliveryFeeFor(%d) = %d, want %d", sub, got, want)
		}
	}
}

func TestMissingAmount(t *testing.T) {
	lines := []Line{{ProductID: "a", UnitPricePaise: 1000, Qty: 3}, {ProductID: "b", UnitPricePaise: 500, Qty: 2}}
	amt, all := MissingAmount(lines, map[string]int{"a": 1, "b": 2})
	if amt != 2000 || all {
		t.Fatalf("partial: amount %d all %v", amt, all)
	}
	amt, all = MissingAmount(lines, map[string]int{})
	if amt != 4000 || !all {
		t.Fatalf("none picked: amount %d all %v", amt, all)
	}
	amt, _ = MissingAmount(lines, map[string]int{"a": 99, "b": -4})
	if amt != 1000 {
		t.Fatalf("picked counts must be clamped to [0, qty]; amount %d", amt)
	}
}

func TestRefundableRemaining(t *testing.T) {
	o := Order{TotalPaise: 5000, RefundRequestedPaise: 1200}
	if o.RefundableRemaining() != 3800 {
		t.Fatal(o.RefundableRemaining())
	}
	o.RefundRequestedPaise = 9000
	if o.RefundableRemaining() != 0 {
		t.Fatal("must never go negative")
	}
}
