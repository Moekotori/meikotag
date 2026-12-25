package library

import (
	"context"
	"sync"
)

// Explicit paths arrive in the user's order. Assign slots before probing
// so a slow first file can neither reorder the index nor grow a backlog.
func probeInOrder(ctx context.Context, n int, input <-chan candidate, output chan<- answer, probe func(candidate) answer) {
	type request struct {
		item candidate
		slot chan answer
	}
	slots := make([]chan answer, 2*n)
	for i := range slots {
		slots[i] = make(chan answer, 1)
	}
	queue := make(chan request, len(slots))
	var workers sync.WaitGroup
	for range n {
		workers.Go(func() {
			for req := range queue {
				if ctx.Err() != nil {
					return
				}
				req.slot <- probe(req.item)
			}
		})
	}
	defer workers.Wait()
	defer close(queue)
	sent, received := 0, 0
	for input != nil || received < sent {
		var read <-chan candidate
		var head <-chan answer
		if sent-received < len(slots) {
			read = input
		}
		if received < sent {
			head = slots[received%len(slots)]
		}
		select {
		case <-ctx.Done():
			return
		case item, ok := <-read:
			if !ok {
				input = nil
				continue
			}
			queue <- request{item, slots[sent%len(slots)]}
			sent++
		case result := <-head:
			select {
			case output <- result:
				received++
			case <-ctx.Done():
				return
			}
		}
	}
}
