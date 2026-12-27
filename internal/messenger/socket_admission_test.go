package messenger

import "testing"

func TestPendingSocketReservationsBounded(t *testing.T) {
	h := NewMessageHub()
	var slots []*messageSubscription
	for i := 0; i < 8; i++ {
		slot, ok := h.reserveSocket(1)
		if !ok {
			t.Fatal("premature limit")
		}
		slots = append(slots, slot)
	}
	if _, ok := h.reserveSocket(1); ok {
		t.Fatal("pending sockets bypass account limit")
	}
	if h.Presence("room") != 0 {
		t.Fatal("pending socket counted presence")
	}
	if !h.attachSocket(slots[0], "room") || h.attachSocket(slots[0], "room") || h.Presence("room") != 1 {
		t.Fatal("attach must happen once")
	}
	h.Unsubscribe(slots[0])
	h.Unsubscribe(slots[0])
	if h.Presence("room") != 0 {
		t.Fatal("detached presence")
	}
	slot, ok := h.reserveSocket(1)
	if !ok {
		t.Fatal("released slot not reusable")
	}
	slots[0] = slot
	for i := 8; i < 256; i++ {
		slot, ok := h.reserveSocket(int64(i + 1))
		if !ok {
			t.Fatal("premature global limit", i)
		}
		slots = append(slots, slot)
	}
	if _, ok := h.reserveSocket(999); ok {
		t.Fatal("pending sockets bypass global cap")
	}
	for _, slot := range slots {
		h.Unsubscribe(slot)
	}
	if h.total != 0 || len(h.accounts) != 0 || len(h.channels) != 0 {
		t.Fatal("leaked admission state")
	}
}
