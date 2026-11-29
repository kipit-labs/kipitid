package client_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
)

// downTransport fails every request while down, counting them; block holds the next one until it is closed.
type downTransport struct {
	mu      sync.Mutex
	down    bool
	calls   int
	block   chan struct{}
	entered chan struct{}
}

func (d *downTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	d.mu.Lock()
	d.calls++
	down, block := d.down, d.block
	d.block = nil
	d.mu.Unlock()
	if block != nil {
		close(d.entered)
		select {
		case <-block:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	if down {
		return nil, errors.New("provider down")
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (d *downTransport) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

// While the provider is down, a failed discovery is remembered a few seconds: sign-ins fail at once instead of each
// waiting on the provider. It is tried again after.
func TestDiscoveryDown(t *testing.T) {
	idp := clienttest.New(t, clientID, secret)
	d := &downTransport{down: true}
	c := client.New(client.Config{Issuer: idp.URL, ClientID: clientID, ClientSecret: secret, AppURL: "http://app.test",
		HTTPClient: &http.Client{Transport: d}}, &fakeApp{})
	now := time.Now()
	client.SetNow(c, func() time.Time { return now })
	ctx := context.Background()
	for range 3 {
		if _, err := c.SignOutURL(ctx, "token"); !errors.Is(err, client.ErrUnavailable) {
			t.Fatalf("down: %v", err)
		}
	}
	if d.count() != 1 {
		t.Errorf("asked the provider %d times while down", d.count())
	}
	d.mu.Lock()
	d.down = false
	d.mu.Unlock()
	now = now.Add(10 * time.Second)
	if u, err := c.SignOutURL(ctx, "token"); err != nil || u == "" {
		t.Errorf("back up: %q, %v", u, err)
	}
}

// One slow discovery doesn't hold the others in line: a request that gives up returns at once.
func TestDiscoveryNotInLine(t *testing.T) {
	idp := clienttest.New(t, clientID, secret)
	d := &downTransport{block: make(chan struct{}), entered: make(chan struct{})}
	release := d.block
	c := client.New(client.Config{Issuer: idp.URL, ClientID: clientID, ClientSecret: secret, AppURL: "http://app.test",
		HTTPClient: &http.Client{Transport: d}}, &fakeApp{})
	slow := make(chan error, 1)
	go func() {
		_, err := c.SignOutURL(context.Background(), "token")
		slow <- err
	}()
	<-d.entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	quick := make(chan error, 1)
	go func() {
		_, err := c.SignOutURL(ctx, "token")
		quick <- err
	}()
	select {
	case err := <-quick:
		if !errors.Is(err, client.ErrUnavailable) {
			t.Errorf("gave up: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("waited on the slow discovery")
	}
	close(release)
	if err := <-slow; err != nil {
		t.Errorf("slow discovery: %v", err)
	}
	// The given-up request isn't remembered as the provider being down.
	if _, err := c.SignOutURL(context.Background(), "token"); err != nil {
		t.Errorf("after: %v", err)
	}
}
