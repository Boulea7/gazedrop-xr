package events

import (
	"sync"
	"testing"
)

func TestProgressRemainsAvailableAsSubscribersReconnect(t *testing.T) {
	h := NewHub()
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; i < 250; i++ {
			_, cancel := h.Subscribe()
			cancel()
		}
	})
	for i := 0; i < 250; i++ {
		h.Publish("transfer.progress", i)
	}
	wg.Wait()
	updates, cancel := h.Subscribe()
	defer cancel()
	h.Publish("transfer.completed", 250)
	if event := <-updates; event.Type != "transfer.completed" {
		t.Fatalf("unexpected event %s", event.Type)
	}
}
