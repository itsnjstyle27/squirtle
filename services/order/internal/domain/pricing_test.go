package domain

import (
	"errors"
	"testing"
	"time"
)

var noon = time.Date(2026, 10, 27, 12, 0, 0, 0, IST)

func lines(pairs ...int64) []PricedLine {
	var out []PricedLine
	for i := 0; i+2 < len(pairs)+1; i += 3 {
		out = append(out, PricedLine{UnitPricePaise: pairs[i], MRPPaise: pairs[i+1], Qty: int(pairs[i+2])})
	}
	return out
}

func TestQuoteFees(t *testing.T) {
	tests := []struct {
		name  string
		in    QuoteInput
		check func(t *testing.T, b Bill)
	}{
		{"small cart pays delivery, handling and small cart fee", QuoteInput{Lines: lines(5000, 6000, 1), At: noon}, func(t *testing.T, b Bill) {
			if b.DeliveryFeePaise != 2500 || b.HandlingFeePaise != 400 || b.SmallCartFeePaise != 2000 || b.TotalPaise != 5000+2500+400+2000 {
				t.Fatalf("bill %+v", b)
			}
			if b.FreeDeliveryGap != 14900 || b.SmallCartGap != 4900 || b.SavingsPaise != 1000 {
				t.Fatalf("gaps/savings %+v", b)
			}
		}},
		{"free delivery at the threshold", QuoteInput{Lines: lines(19900, 19900, 1), At: noon}, func(t *testing.T, b Bill) {
			if b.DeliveryFeePaise != 0 || b.SmallCartFeePaise != 0 || b.TotalPaise != 19900+400 {
				t.Fatalf("bill %+v", b)
			}
		}},
		{"late night fee after 11 pm IST", QuoteInput{Lines: lines(30000, 30000, 1), At: time.Date(2026, 10, 27, 23, 30, 0, 0, IST)}, func(t *testing.T, b Bill) {
			if b.LateNightFeePaise != 1500 {
				t.Fatalf("bill %+v", b)
			}
		}},
		{"no late night fee at 6 am IST (UTC input)", QuoteInput{Lines: lines(30000, 30000, 1), At: time.Date(2026, 10, 27, 0, 30, 0, 0, time.UTC)}, func(t *testing.T, b Bill) {
			if b.LateNightFeePaise != 0 {
				t.Fatalf("bill %+v", b)
			}
		}},
		{"tip is added", QuoteInput{Lines: lines(30000, 30000, 1), At: noon, TipPaise: 3000}, func(t *testing.T, b Bill) {
			if b.TipPaise != 3000 || b.TotalPaise != 30000+400+3000 {
				t.Fatalf("bill %+v", b)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := Quote(tt.in, DefaultFees)
			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, b)
		})
	}
}

func TestQuoteCoupons(t *testing.T) {
	t.Run("percent coupon is capped", func(t *testing.T) {
		b, err := Quote(QuoteInput{Lines: lines(100000, 100000, 1), CouponCode: "save10", At: noon}, DefaultFees)
		if err != nil || b.CouponCode != "SAVE10" || b.CouponDiscountPaise != 7500 || b.TotalPaise != 100000-7500+400 {
			t.Fatalf("bill %+v, err %v", b, err)
		}
	})
	t.Run("flat coupon needs its minimum and keeps free delivery", func(t *testing.T) {
		b, err := Quote(QuoteInput{Lines: lines(22000, 22000, 1), CouponCode: "WELCOME100", FirstOrder: true, At: noon}, DefaultFees)
		if err == nil {
			t.Fatalf("WELCOME100 needs ₹299; got %+v", b)
		}
		b, err = Quote(QuoteInput{Lines: lines(30000, 30000, 1), CouponCode: "WELCOME100", FirstOrder: true, At: noon}, DefaultFees)
		if err != nil || b.CouponDiscountPaise != 10000 || b.DeliveryFeePaise != 0 || b.TotalPaise != 20000+400 {
			t.Fatalf("bill %+v, err %v", b, err)
		}
	})
	t.Run("first order only", func(t *testing.T) {
		b, err := Quote(QuoteInput{Lines: lines(30000, 30000, 1), CouponCode: "WELCOME100", At: noon}, DefaultFees)
		if !errors.Is(err, ErrCoupon) || b.CouponDiscountPaise != 0 || b.TotalPaise != 30400 {
			t.Fatalf("bill %+v, err %v", b, err)
		}
	})
	t.Run("free delivery coupon waives the fee", func(t *testing.T) {
		b, err := Quote(QuoteInput{Lines: lines(15000, 15000, 1), CouponCode: "FREEDEL", At: noon}, DefaultFees)
		if err != nil || b.DeliveryFeePaise != 0 || b.CouponDiscountPaise != 2500 || b.ItemDiscountPaise != 0 || b.TotalPaise != 15400 || b.FreeDeliveryGap != 0 {
			t.Fatalf("bill %+v, err %v", b, err)
		}
	})
	t.Run("unknown code", func(t *testing.T) {
		if _, err := Quote(QuoteInput{Lines: lines(15000, 15000, 1), CouponCode: "NOPE"}, DefaultFees); !errors.Is(err, ErrCoupon) {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("tip out of range", func(t *testing.T) {
		if _, err := Quote(QuoteInput{Lines: lines(15000, 15000, 1), TipPaise: 50000}, DefaultFees); !errors.Is(err, ErrTip) {
			t.Fatalf("err %v", err)
		}
	})
}

func TestRupees(t *testing.T) {
	if Rupees(10000) != "₹100" || Rupees(12550) != "₹125.50" {
		t.Fatal(Rupees(10000), Rupees(12550))
	}
}

// TestBillAddsUp mirrors the orders_total_consistent CHECK constraint.
func TestBillAddsUp(t *testing.T) {
	for _, code := range []string{"", "FLAT50", "SAVE10", "FREEDEL"} {
		b, _ := Quote(QuoteInput{Lines: lines(60000, 70000, 1), CouponCode: code, TipPaise: 3000, At: noon}, DefaultFees)
		want := b.ItemTotalPaise - b.ItemDiscountPaise + b.DeliveryFeePaise + b.HandlingFeePaise + b.SmallCartFeePaise + b.LateNightFeePaise + b.TipPaise
		if b.TotalPaise != want {
			t.Fatalf("%s: total %d, parts add to %d", code, b.TotalPaise, want)
		}
	}
}
