package client

import "time"

// SetNow replaces the client's clock.
func SetNow(c *Client, now func() time.Time) { c.now = now }

// HeldLinks counts the sign-ins held for the link step, expired or not.
func HeldLinks(c *Client) int {
	c.linkMu.Lock()
	defer c.linkMu.Unlock()
	return len(c.links)
}

// SetMaxLinks replaces how many sign-ins the client holds at most.
func SetMaxLinks(c *Client, n int) { c.maxLinks = n }

// SetAfter replaces the timer Run waits on between pokes.
func SetAfter(p *Puller, after func(time.Duration) <-chan time.Time) { p.after = after }
