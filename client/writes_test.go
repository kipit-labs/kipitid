package client_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
)

// The writes go to kipitid as the user, and kipitid's refusals come back as social's errors where social has them.
func TestWrites(t *testing.T) {
	e := newSyncEnv(t)
	ctx := context.Background()
	if rel, err := e.c.AddFriend(ctx, "ana", "bo"); err != nil || rel != social.RelationOutgoing {
		t.Errorf("AddFriend = %q, %v", rel, err)
	}
	if err := e.c.RemoveFriend(ctx, "ana", "bo"); err != nil {
		t.Errorf("RemoveFriend = %v", err)
	}
	if err := e.c.AcceptFriend(ctx, "ana", "bo"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("AcceptFriend = %v", err)
	}
	name := "Ana B"
	if u, err := e.c.UpdateProfile(ctx, "ana", client.ProfileRequest{Name: &name}); err != nil || u.Name != "Ana B" || u.Subject != "ana" {
		t.Errorf("UpdateProfile = %+v, %v", u, err)
	}
	if n, err := e.c.ImportFriendships(ctx, client.ImportRequest{Friendships: []client.Friendship{{Requester: "ana", Addressee: "bo"}},
		Done: []string{"ana"}, Linked: "ana"}); err != nil || n != 2 {
		t.Errorf("ImportFriendships = %d, %v", n, err)
	}
	for subject, want := range map[string]error{"self": social.ErrSelfFriend, "taken": social.ErrConflict} {
		if _, err := e.c.UpdateProfile(ctx, subject, client.ProfileRequest{}); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", subject, err, want)
		}
	}
	var apiErr *client.APIError
	if _, err := e.c.UpdateProfile(ctx, "banned", client.ProfileRequest{}); !errors.As(err, &apiErr) || apiErr.Code != "user_banned" ||
		apiErr.Error() != "kipitid: user_banned!" {
		t.Errorf("banned: %v", err)
	}
	want := []string{
		`POST /api/v1/friendships {"from":"ana","to":"bo"}`,
		`DELETE /api/v1/friendships {"from":"ana","to":"bo"}`,
		`POST /api/v1/friendships/accept {"from":"ana","to":"bo"}`,
		`PATCH /api/v1/users/ana {"name":"Ana B"}`,
		`POST /api/v1/import/friendships {"friendships":[{"requester":"ana","addressee":"bo","accepted":false}],"done":["ana"],"linked":"ana"}`,
	}
	if got := strings.Join(e.k.writes[:5], "\n"); got != strings.Join(want, "\n") {
		t.Errorf("writes:\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}
