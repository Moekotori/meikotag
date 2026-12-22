package media

import "weak"

// A save may resume on a different CPU after every disk call. Make idle
// blocks available across workers, but let GC reclaim all of them when
// there is memory pressure. Readers and writers never share a live block.
type streamBlock [512 << 10]byte

var spareBlocks = make(chan weak.Pointer[streamBlock], 8)

func borrowBlock() *streamBlock {
	for {
		select {
		case ptr := <-spareBlocks:
			if b := ptr.Value(); b != nil {
				return b
			}
		default:
			return new(streamBlock)
		}
	}
}

func (b *streamBlock) release() {
	select {
	case spareBlocks <- weak.Make(b):
	default:
	}
}
