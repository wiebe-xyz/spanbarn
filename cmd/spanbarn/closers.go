package main

// closers collects the cleanups of a bootstrap in the order it acquires its
// resources and runs them in reverse, as a function's defers would. A mode that
// acquires resources across several step functions registers each cleanup where
// it acquires the resource and defers run once at the top.
type closers []func()

func (c *closers) add(f func()) { *c = append(*c, f) }

// addClose registers a Close whose error has nowhere to go during teardown.
func (c *closers) addClose(closer interface{ Close() error }) {
	c.add(func() { _ = closer.Close() })
}

func (c *closers) run() {
	for i := len(*c) - 1; i >= 0; i-- {
		(*c)[i]()
	}
}
