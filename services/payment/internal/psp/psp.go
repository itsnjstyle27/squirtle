// Package psp is a mock payment service provider: the external company that
// would really move money. It lives inside the payment service for
// convenience but talks to it only the way a real provider would, by
// posting signed webhooks to a URL, asynchronously, with retries.
//
// To exercise idempotency it delivers each webhook twice by default; the
// receiving end must apply it once.
package psp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/itsnjstyle27/squirtle/pkg/backoff"
	"github.com/itsnjstyle27/squirtle/services/payment/internal/domain"
)

// SignatureHeader carries "sha256=<hex hmac of the body>".
const SignatureHeader = "X-PSP-Signature"

// Sign computes the webhook signature for body.
func Sign(secret, body []byte) string {
	m := hmac.New(sha256.New, secret)
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// Verify checks a signature in constant time.
func Verify(secret, body []byte, header string) bool {
	got, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return false
	}
	want, _ := strings.CutPrefix(Sign(secret, body), "sha256=")
	return hmac.Equal([]byte(got), []byte(want))
}

// Provider simulates the provider's side.
type Provider struct {
	WebhookURL string
	Secret     []byte
	Delay      time.Duration
	Duplicates bool
	Client     *http.Client
	Log        *slog.Logger
}

// Charge pretends to process a payment and later reports the result. A
// "timeout" outcome sends nothing at all, like a webhook that never arrives;
// the order saga's payment deadline then has to clean up.
func (p *Provider) Charge(intentID, outcome string) {
	if outcome == domain.OutcomeTimeout {
		p.Log.Info("psp: simulating a lost webhook", slog.String("intent_id", intentID))
		return
	}
	w := domain.Webhook{
		EventID:      "evt_" + uuid.NewString(),
		Type:         domain.WebhookSucceeded,
		IntentID:     intentID,
		PSPReference: "psp_" + strings.ReplaceAll(uuid.NewString()[:13], "-", ""),
	}
	if outcome == domain.OutcomeFail {
		w.Type, w.Reason = domain.WebhookFailed, "card_declined"
	}
	go func() {
		time.Sleep(p.Delay)
		deliveries := 1
		if p.Duplicates {
			deliveries = 2
		}
		for i := range deliveries {
			if err := p.deliver(context.Background(), w); err != nil {
				p.Log.Error("psp: webhook delivery gave up", slog.String("event_id", w.EventID), slog.Int("delivery", i+1), slog.Any("error", err))
			}
		}
	}()
}

const maxAttempts = 6

// deliver posts one webhook, retrying non-2xx responses like a real provider.
func (p *Provider) deliver(ctx context.Context, w domain.Webhook) error {
	body, err := json.Marshal(w)
	if err != nil {
		return err
	}
	for attempt := 1; ; attempt++ {
		err := p.post(ctx, body)
		if err == nil || attempt == maxAttempts {
			return err
		}
		backoff.Sleep(ctx, backoff.Jittered(attempt, 500*time.Millisecond, 8*time.Second))
	}
}

func (p *Provider) post(ctx context.Context, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(SignatureHeader, Sign(p.Secret, body))
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
