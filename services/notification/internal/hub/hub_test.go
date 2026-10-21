package hub

import (
	"context"
	"testing"
)

func TestRouting(t *testing.T) {
	h, err := New()
	if err != nil {
		t.Fatal(err)
	}
	alice := h.Customer("alice")
	bob := h.Customer("bob")
	hsr := h.Staff("blr-hsr")
	all := h.Staff("")
	ctx := context.Background()

	h.Publish(ctx, Message{Type: "OrderStatusChanged", UserID: "alice", StoreID: "blr-hsr"})
	h.Publish(ctx, Message{Type: "OrderStatusChanged", UserID: "bob", StoreID: "blr-jayanagar"})

	if len(alice.C) != 1 || len(bob.C) != 1 {
		t.Fatalf("customers must only see their own orders: alice=%d bob=%d", len(alice.C), len(bob.C))
	}
	if len(hsr.C) != 1 {
		t.Fatalf("store staff must see only their store: %d", len(hsr.C))
	}
	if len(all.C) != 2 {
		t.Fatalf("all-store staff must see everything: %d", len(all.C))
	}

	h.Publish(ctx, Message{Type: "Anonymous"}) // no user: never to customers
	if len(alice.C) != 1 {
		t.Fatal("message without a user leaked to a customer")
	}
}

func TestSlowClientDoesNotBlock(t *testing.T) {
	h, _ := New()
	slow := h.Customer("u")
	for range cap(slow.C) + 10 {
		h.Publish(context.Background(), Message{UserID: "u"})
	}
	if len(slow.C) != cap(slow.C) {
		t.Fatalf("buffer = %d", len(slow.C))
	}
	h.Remove(slow)
	h.Publish(context.Background(), Message{UserID: "u"}) // must not panic or block
}
