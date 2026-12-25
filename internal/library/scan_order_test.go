package library

import (
	"context"
	"testing"
)

func TestOrderedProbe(t *testing.T) {
	const files = 289
	input := make(chan candidate, files)
	for id := range files {
		input <- candidate{id: int64(id)}
	}
	close(input)
	out := make(chan answer, files)
	second := make(chan struct{})
	probeInOrder(t.Context(), 3, input, out, func(c candidate) answer {
		switch c.id {
		case 0:
			<-second
		case 1:
			close(second)
		}
		return answer{candidate: c}
	})
	if len(out) != files {
		t.Fatal(len(out))
	}
	for i := range files {
		if got := <-out; got.id != int64(i) {
			t.Fatalf("result %d arrived at %d", got.id, i)
		}
	}
}

func TestOrderedProbeCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	input, out := make(chan candidate, 1), make(chan answer)
	input <- candidate{}
	probeInOrder(ctx, 2, input, out, func(c candidate) answer {
		cancel()
		return answer{candidate: c}
	})
}
