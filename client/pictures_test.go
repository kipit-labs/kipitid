package client_test

import (
	"context"
	"errors"
	"testing"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/social"
)

// The app asks kipitid for a picture by its own user's id and the version the sync brought.
func TestPicture(t *testing.T) {
	e := newFriendsEnv(t, "ana", "bo")
	ctx := context.Background()
	e.k.SetUser(client.User{Subject: "ana", Name: "Ana", Picture: "V1"})
	e.sync(t)
	if got, err := e.p.Picture(ctx, "app-ana", "V1"); err != nil || string(got) != string(clienttest.Picture("V1")) {
		t.Errorf("Picture = %q, %v", got, err)
	}
	for what, c := range map[string][2]string{"an old version": {"app-ana", "V0"}, "someone without": {"app-bo", "V1"},
		"someone unknown": {"nobody", "V1"}, "a version with a slash": {"app-ana", "../../changes"}} {
		if got, err := e.p.Picture(ctx, c[0], c[1]); !errors.Is(err, social.ErrNotFound) {
			t.Errorf("%s = %q, %v", what, got, err)
		}
	}
}
