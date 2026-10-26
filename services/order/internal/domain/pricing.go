package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Fees is the fee policy. Every amount is paise. The server is the only place
// a bill is computed: the cart page asks for a quote, and placing an order
// recomputes it from catalog prices, so a tampered request cannot change
// what is charged.
type Fees struct {
	FreeDeliveryAbove int64 // item total (before any coupon) at or above which delivery is free
	DeliveryFee       int64
	HandlingFee       int64 // every order: packing material and store costs
	SmallCartBelow    int64 // item total below which the small cart fee applies
	SmallCartFee      int64
	LateNightFee      int64 // between LateNightFrom and LateNightTo, India time
	LateNightFrom     int   // hour, inclusive
	LateNightTo       int   // hour, exclusive
	MaxTip            int64
}

// DefaultFees mirrors what quick-commerce apps in India charge.
var DefaultFees = Fees{
	FreeDeliveryAbove: 19900, DeliveryFee: 2500,
	HandlingFee:    400,
	SmallCartBelow: 9900, SmallCartFee: 2000,
	LateNightFee: 1500, LateNightFrom: 23, LateNightTo: 6,
	MaxTip: 20000,
}

// IST is India Standard Time. A fixed zone, so the distroless image needs no
// time zone database.
var IST = time.FixedZone("IST", 5*3600+30*60)

// TipChoices are the quick tip buttons; any amount up to MaxTip is allowed.
var TipChoices = []int64{2000, 3000, 5000}

// CouponKind says how a coupon discounts.
type CouponKind string

// Coupon kinds.
const (
	CouponFlat         CouponKind = "flat"          // Value paise off the items
	CouponPercent      CouponKind = "percent"       // Value percent off the items, up to MaxDiscount
	CouponFreeDelivery CouponKind = "free_delivery" // delivery fee waived
)

// Coupon is an offer the customer can apply in the cart.
type Coupon struct {
	Code           string     `json:"code"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	Kind           CouponKind `json:"kind"`
	Value          int64      `json:"value"`
	MaxDiscount    int64      `json:"max_discount_paise"`
	MinItemTotal   int64      `json:"min_item_total_paise"`
	FirstOrderOnly bool       `json:"first_order_only"`
}

// Coupons are the offers on the cart page.
var Coupons = []Coupon{
	{Code: "WELCOME100", Title: "₹100 off your first order", Description: "On your first order of ₹299 or more", Kind: CouponFlat, Value: 10000, MinItemTotal: 29900, FirstOrderOnly: true},
	{Code: "FLAT50", Title: "Flat ₹50 off", Description: "On orders of ₹499 or more", Kind: CouponFlat, Value: 5000, MinItemTotal: 49900},
	{Code: "SAVE10", Title: "10% off, up to ₹75", Description: "On orders of ₹249 or more", Kind: CouponPercent, Value: 10, MaxDiscount: 7500, MinItemTotal: 24900},
	{Code: "FREEDEL", Title: "Free delivery", Description: "On orders of ₹99 or more", Kind: CouponFreeDelivery, MinItemTotal: 9900},
}

// FindCoupon looks a code up, ignoring case and spaces.
func FindCoupon(code string) (Coupon, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	i := slices.IndexFunc(Coupons, func(c Coupon) bool { return c.Code == code })
	if i < 0 {
		return Coupon{}, false
	}
	return Coupons[i], true
}

// ErrCoupon is wrapped by every reason a coupon cannot be applied.
var ErrCoupon = errors.New("coupon cannot be applied")

// ErrTip is returned for a negative or too large tip.
var ErrTip = errors.New("tip must be between ₹0 and ₹200")

// PricedLine is one cart line with catalog prices.
type PricedLine struct {
	UnitPricePaise int64
	MRPPaise       int64
	Qty            int
}

// QuoteInput is everything a bill depends on.
type QuoteInput struct {
	Lines      []PricedLine
	CouponCode string
	TipPaise   int64
	At         time.Time
	FirstOrder bool // the customer has no earlier order that went through
}

// Bill is the price breakdown shown in the cart and stored on the order.
type Bill struct {
	ItemTotalPaise      int64  `json:"item_total_paise"` // selling prices
	MRPTotalPaise       int64  `json:"mrp_total_paise"`
	DeliveryFeePaise    int64  `json:"delivery_fee_paise"`
	HandlingFeePaise    int64  `json:"handling_fee_paise"`
	SmallCartFeePaise   int64  `json:"small_cart_fee_paise"`
	LateNightFeePaise   int64  `json:"late_night_fee_paise"`
	CouponCode          string `json:"coupon_code,omitempty"`
	CouponDiscountPaise int64  `json:"coupon_discount_paise"` // includes a waived delivery fee
	ItemDiscountPaise   int64  `json:"item_discount_paise"`   // the part of the coupon taken off the items
	TipPaise            int64  `json:"tip_paise"`
	TotalPaise          int64  `json:"total_paise"`
	SavingsPaise        int64  `json:"savings_paise"`           // MRP discount + coupon
	FreeDeliveryGap     int64  `json:"free_delivery_gap_paise"` // add this much for free delivery
	SmallCartGap        int64  `json:"small_cart_gap_paise"`    // add this much to avoid the small cart fee
}

// Quote prices a cart. A coupon that does not apply returns an error wrapping
// ErrCoupon with the reason, and the bill without the coupon, so the cart can
// show both.
func Quote(in QuoteInput, f Fees) (Bill, error) {
	var b Bill
	for _, l := range in.Lines {
		b.ItemTotalPaise += l.UnitPricePaise * int64(l.Qty)
		b.MRPTotalPaise += max(l.MRPPaise, l.UnitPricePaise) * int64(l.Qty)
	}
	if in.TipPaise < 0 || in.TipPaise > f.MaxTip {
		return b, ErrTip
	}

	var couponErr error
	var coupon Coupon
	if code := strings.TrimSpace(in.CouponCode); code != "" {
		c, ok := FindCoupon(code)
		switch {
		case !ok:
			couponErr = fmt.Errorf("%w: %q is not a valid code", ErrCoupon, strings.ToUpper(code))
		case b.ItemTotalPaise < c.MinItemTotal:
			couponErr = fmt.Errorf("%w: add items worth %s more to use %s", ErrCoupon, Rupees(c.MinItemTotal-b.ItemTotalPaise), c.Code)
		case c.FirstOrderOnly && !in.FirstOrder:
			couponErr = fmt.Errorf("%w: %s is only for your first order", ErrCoupon, c.Code)
		default:
			coupon = c
		}
	}

	itemDiscount := int64(0)
	switch coupon.Kind {
	case CouponFlat:
		itemDiscount = min(coupon.Value, b.ItemTotalPaise)
	case CouponPercent:
		itemDiscount = b.ItemTotalPaise * coupon.Value / 100
		if coupon.MaxDiscount > 0 {
			itemDiscount = min(itemDiscount, coupon.MaxDiscount)
		}
	}
	payable := b.ItemTotalPaise - itemDiscount

	if b.ItemTotalPaise < f.FreeDeliveryAbove {
		b.DeliveryFeePaise = f.DeliveryFee
		b.FreeDeliveryGap = f.FreeDeliveryAbove - b.ItemTotalPaise
	}
	b.HandlingFeePaise = f.HandlingFee
	if b.ItemTotalPaise < f.SmallCartBelow {
		b.SmallCartFeePaise = f.SmallCartFee
		b.SmallCartGap = f.SmallCartBelow - b.ItemTotalPaise
	}
	if lateNight(in.At, f) {
		b.LateNightFeePaise = f.LateNightFee
	}

	b.CouponDiscountPaise = itemDiscount
	b.ItemDiscountPaise = itemDiscount
	if coupon.Kind == CouponFreeDelivery {
		b.CouponDiscountPaise = b.DeliveryFeePaise
		b.DeliveryFeePaise = 0
		b.FreeDeliveryGap = 0
	}
	if coupon.Code != "" {
		b.CouponCode = coupon.Code
	}
	b.TipPaise = in.TipPaise
	b.TotalPaise = payable + b.DeliveryFeePaise + b.HandlingFeePaise + b.SmallCartFeePaise + b.LateNightFeePaise + b.TipPaise
	b.SavingsPaise = b.MRPTotalPaise - b.ItemTotalPaise + b.CouponDiscountPaise
	return b, couponErr
}

func lateNight(at time.Time, f Fees) bool {
	if at.IsZero() || f.LateNightFee == 0 {
		return false
	}
	h := at.In(IST).Hour()
	if f.LateNightFrom > f.LateNightTo {
		return h >= f.LateNightFrom || h < f.LateNightTo
	}
	return h >= f.LateNightFrom && h < f.LateNightTo
}

// Rupees formats paise for messages: 12550 -> "₹125.50", 10000 -> "₹100".
func Rupees(p int64) string {
	if p%100 == 0 {
		return fmt.Sprintf("₹%d", p/100)
	}
	return fmt.Sprintf("₹%d.%02d", p/100, p%100)
}
