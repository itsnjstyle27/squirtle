package psp

import "testing"

func TestSignVerify(t *testing.T) {
	secret := []byte("s3cret")
	body := []byte(`{"event_id":"evt_1"}`)
	sig := Sign(secret, body)
	if !Verify(secret, body, sig) {
		t.Fatal("valid signature rejected")
	}
	for name, tc := range map[string]struct {
		secret, body []byte
		sig          string
	}{
		"tampered body": {secret, []byte(`{"event_id":"evt_2"}`), sig},
		"wrong secret":  {[]byte("other"), body, sig},
		"no prefix":     {secret, body, sig[len("sha256="):]},
		"empty":         {secret, body, ""},
	} {
		if Verify(tc.secret, tc.body, tc.sig) {
			t.Errorf("%s: forged signature accepted", name)
		}
	}
}
