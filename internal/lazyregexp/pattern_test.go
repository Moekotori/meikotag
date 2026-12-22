package lazyregexp

import (
	"regexp"
	"sync"
	"testing"
)

func TestConcurrentFirstUse(t *testing.T) {
	const expr = `^(\d+)\s+(.+)$`
	p := New(expr)
	if p.String() != expr || p.re != nil {
		t.Fatal("reading pattern text should not compile the pattern")
	}
	const n = 16
	var group sync.WaitGroup
	var seen [n]*regexp.Regexp
	start := make(chan struct{})
	for i := range n {
		group.Go(func() {
			<-start
			if fields := p.FindStringSubmatch("08  海岸線"); len(fields) != 3 || fields[2] != "海岸線" {
				t.Error(fields)
			}
			seen[i] = p.compiled()
		})
	}
	close(start)
	group.Wait()
	for _, re := range seen {
		if re == nil || re != p.re {
			t.Fatal("workers did not share the compiled pattern")
		}
	}
}
