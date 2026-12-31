package client_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// spaceCopy is an app's spaces, by kipitid's id: what each is and has, "empty" with nobody in, "own" once unlinked.
type spaceCopy struct {
	got map[string]string
	// failOn names the method that fails, with errBoom.
	failOn string
}

func (c *spaceCopy) PutSpace(_ context.Context, s spaces.Space) error {
	if c.failOn == "PutSpace" {
		return errBoom
	}
	out := fmt.Sprintf("%s/%s/%s/%s", s.Name, s.Kind, s.Starts, s.Ends)
	if s.ArchivedAt != nil {
		out += "/archived"
	}
	for _, m := range s.Members {
		out += fmt.Sprintf(" %s:%s", m.PersonID, m.Role)
	}
	c.got[s.ID] = out
	return nil
}

func (c *spaceCopy) EmptySpace(_ context.Context, id string) error {
	if _, ok := c.got[id]; ok {
		c.got[id] = "empty"
	}
	return nil
}

func (c *spaceCopy) UnlinkSpace(_ context.Context, id string) error {
	if c.failOn == "UnlinkSpace" {
		return errBoom
	}
	if _, ok := c.got[id]; ok {
		c.got[id] = "own"
	}
	return nil
}

type spacesEnv struct {
	*friendsEnv
	copy   *spaceCopy
	spaces *client.Spaces
}

// newSpacesEnv is an app of Ana, Bo and Cy, Ana being friends with both at kipitid, and "local", not at kipitid.
func newSpacesEnv(t *testing.T) *spacesEnv {
	t.Helper()
	e := &spacesEnv{friendsEnv: newFriendsEnv(t, "ana", "bo", "cy"), copy: &spaceCopy{got: map[string]string{}}}
	for _, s := range []string{"bo", "cy"} {
		if err := e.k.Befriend("ana", s, true); err != nil {
			t.Fatal(err)
		}
	}
	e.p.CopySpaces(e.copy)
	e.spaces = e.p.Spaces()
	e.sync(t)
	return e
}

func ptr[T any](v T) *T { return &v }

// Every action goes to kipitid as the user's subject, and the app's copy has it when it returns.
func TestSpacesWrites(t *testing.T) {
	e := newSpacesEnv(t)
	ctx := context.Background()
	id, err := e.spaces.Create(ctx, "app-ana", spaces.Space{Name: "Vercors", Kind: spaces.Trip, Starts: "2027-06-12", Ends: "2027-06-14",
		Members: []spaces.Member{{PersonID: "app-bo", Role: spaces.Editor}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		what string
		do   func() error
		want string
	}{
		{"made", func() error { return nil }, "Vercors/trip/2027-06-12/2027-06-14 app-ana:owner app-bo:editor"},
		{"dates", func() error {
			return e.spaces.Edit(ctx, "app-bo", id, spaces.Change{Starts: ptr("2027-06-13"), Ends: ptr("2027-06-15")})
		}, "Vercors/trip/2027-06-13/2027-06-15 app-ana:owner app-bo:editor"},
		{"no dates", func() error { return e.spaces.Edit(ctx, "app-bo", id, spaces.Change{Starts: ptr(""), Ends: ptr("")}) },
			"Vercors/trip// app-ana:owner app-bo:editor"},
		{"archived", func() error {
			return e.spaces.Edit(ctx, "app-ana", id, spaces.Change{Name: ptr("Hike"), Kind: ptr(spaces.Other), Archived: ptr(true)})
		}, "Hike/other///archived app-ana:owner app-bo:editor"},
		{"added", func() error { return e.spaces.SetMember(ctx, "app-ana", id, "app-cy", spaces.Viewer) },
			"Hike/other///archived app-ana:owner app-bo:editor app-cy:viewer"},
		{"taken out", func() error { return e.spaces.RemoveMember(ctx, "app-ana", id, "app-bo") },
			"Hike/other///archived app-ana:owner app-cy:viewer"},
		{"left", func() error { return e.spaces.RemoveMember(ctx, "app-cy", id, "app-cy") }, "Hike/other///archived app-ana:owner"},
		{"deleted", func() error { return e.spaces.Delete(ctx, "app-ana", id) }, "own"},
	} {
		if err := step.do(); err != nil || e.copy.got[id] != step.want {
			t.Errorf("%s: %v, the app has %q, want %q", step.what, err, e.copy.got[id], step.want)
		}
	}
	if len(e.k.Spaces()) != 0 {
		t.Errorf("kipitid still has %+v", e.k.Spaces())
	}
}

// kipitid's refusals come back as the spaces' own errors.
func TestSpacesRefused(t *testing.T) {
	e := newSpacesEnv(t)
	ctx := context.Background()
	flat := spaces.Space{Name: "Flat", Kind: spaces.Flat}
	with := func(id string) spaces.Space {
		s := flat
		s.Members = []spaces.Member{{PersonID: id, Role: spaces.Viewer}}
		return s
	}
	id, err := e.spaces.Create(ctx, "app-ana", with("app-bo"))
	if err != nil {
		t.Fatal(err)
	}
	create := func(by string, s spaces.Space) error {
		_, err := e.spaces.Create(ctx, by, s)
		return err
	}
	for what, c := range map[string]struct{ got, want error }{
		"signed out":             {create("", flat), social.ErrUnauthorized},
		"delete, signed out":     {e.spaces.Delete(ctx, "", id), social.ErrUnauthorized},
		"by someone not linked":  {create("local", flat), social.ErrNotFound},
		"with someone not there": {create("app-ana", with("local")), social.ErrNotFound},
		"add someone not there":  {e.spaces.SetMember(ctx, "app-ana", id, "local", spaces.Viewer), social.ErrNotFound},
		"remove the same":        {e.spaces.RemoveMember(ctx, "app-ana", id, "local"), social.ErrNotFound},
		"with a stranger":        {create("app-bo", with("app-cy")), spaces.ErrNotFriend},
		"no name":                {create("app-ana", spaces.Space{Kind: spaces.Flat}), spaces.ErrName},
		"a viewer renames":       {e.spaces.Edit(ctx, "app-bo", id, spaces.Change{Name: ptr("Mine")}), spaces.ErrRole},
		"someone who isn't in":   {e.spaces.Delete(ctx, "app-cy", id), social.ErrNotFound},
		"the last owner leaves":  {e.spaces.RemoveMember(ctx, "app-ana", id, "app-ana"), spaces.ErrLastOwner},
		"another space's route":  {e.spaces.Delete(ctx, "app-ana", id+"/members"), social.ErrNotFound},
	} {
		if !errors.Is(c.got, c.want) {
			t.Errorf("%s = %v, want %v", what, c.got, c.want)
		}
	}
	if got := e.k.Spaces(); len(got) != 1 || got[0].Name != "Flat" || len(got[0].Members) != 2 {
		t.Errorf("kipitid has %+v", got)
	}
}

// What other apps do comes with the sync, by events or by snapshot; a space only missing from a snapshot stays.
func TestSpacesSync(t *testing.T) {
	e := newSpacesEnv(t)
	ctx := context.Background()
	act := func(do func(*spaces.Service) error) {
		t.Helper()
		if err := e.k.ActOnSpaces(do); err != nil {
			t.Fatal(err)
		}
	}
	made := func(by, name string, members ...spaces.Member) (id string) {
		t.Helper()
		act(func(s *spaces.Service) (err error) {
			id, err = s.Create(ctx, by, spaces.Space{Name: name, Kind: spaces.Flat, Members: members})
			return err
		})
		return id
	}
	shared := made("ana", "Shared", spaces.Member{PersonID: "bo", Role: spaces.Viewer})
	gone := made("ana", "Gone")
	e.sync(t)
	if e.copy.got[shared] != "Shared/flat// app-ana:owner app-bo:viewer" || e.copy.got[gone] != "Gone/flat// app-ana:owner" {
		t.Fatalf("after events: %q", e.copy.got)
	}

	// Ana's account goes: Bo owns what they shared.
	act(func(s *spaces.Service) error { return s.Delete(ctx, "ana", gone) })
	alone := made("ana", "Alone")
	e.k.DeleteUser("ana")
	e.copy.got["restored"] = "a space kipitid lost"
	want := fmt.Sprintf("%s=%q %s=%q %s=%q", "restored", "a space kipitid lost", shared, "Shared/flat// app-bo:owner", gone, "own")
	for _, how := range []string{"events", "a snapshot"} {
		e.sync(t)
		var got []string
		for id, s := range e.copy.got {
			if id != alone {
				got = append(got, fmt.Sprintf("%s=%q", id, s))
			}
		}
		slices.Sort(got)
		if strings.Join(got, " ") != want {
			t.Errorf("by %s: %s, want %s", how, strings.Join(got, " "), want)
		}
		e.copy.got[gone], e.copy.got[shared] = "stale", "stale"
		e.k.NewEpoch()
	}

	// A copy that fails keeps the cursor where it was: the change comes again.
	made("bo", "Late")
	for _, m := range []string{"PutSpace", "UnlinkSpace"} {
		e.copy.failOn = m
		if err := e.p.Sync(ctx); !errors.Is(err, errBoom) {
			t.Errorf("%s fails: %v", m, err)
		}
	}
}

// An app without spaces doesn't ask for them, and goes on when it is sent some.
func TestNoSpaces(t *testing.T) {
	e := newFriendsEnv(t, "ana")
	if err := e.k.ActOnSpaces(func(s *spaces.Service) error {
		id, err := s.Create(context.Background(), "ana", spaces.Space{Name: "x", Kind: spaces.Flat})
		if err == nil {
			err = s.Delete(context.Background(), "ana", id)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.sync(t)
	e.k.NewEpoch()
	e.sync(t)
}

// In a restricted app, a space comes with those of its people, maybe none; and someone the app doesn't have yet is left
// out until a later event.
func TestSpaceWithoutMembers(t *testing.T) {
	e := newSyncEnv(t)
	c := &spaceCopy{got: map[string]string{"s1": "Flat, with Ana"}}
	e.p.CopySpaces(c)
	e.k.setUser(user("ana", "Ana"))
	e.sync(t)
	send := func(s client.Space) {
		e.k.raw(client.EventSpaceUpserted, "")
		e.k.events[len(e.k.events)-1].SpaceID, e.k.events[len(e.k.events)-1].Space = s.ID, &s
		e.sync(t)
	}
	send(client.Space{ID: "s1", Members: []client.SpaceMember{}})
	send(client.Space{ID: "s2", Members: []client.SpaceMember{}}) // never had it
	if len(c.got) != 1 || c.got["s1"] != "empty" {
		t.Errorf("with nobody: %q", c.got)
	}
	send(client.Space{ID: "s1", Name: "Flat", Kind: spaces.Flat, Members: []client.SpaceMember{{Subject: "zoe", Role: spaces.Owner}, {Subject: "ana", Role: spaces.Viewer}}})
	if c.got["s1"] != "Flat/flat// app-ana:viewer" {
		t.Errorf("without Zoe: %q", c.got)
	}
	e.app.failOn = "UserID"
	e.k.raw(client.EventSpaceUpserted, "")
	e.k.events[len(e.k.events)-1].Space = &client.Space{ID: "s1", Members: []client.SpaceMember{{Subject: "ana"}}}
	if err := e.p.Sync(context.Background()); !errors.Is(err, errBoom) {
		t.Errorf("the app's ids can't be read: %v", err)
	}
}
