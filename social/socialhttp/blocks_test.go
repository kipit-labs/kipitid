package socialhttp_test

import (
	"fmt"
	"testing"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

func TestBlockRoutes(t *testing.T) {
	w := newWorld(t)
	bo := `{"id":"` + w.bo + `","name":"Bo"}`
	w.run(t, []call{
		{"signed out", "PUT", "/api/social/blocks/" + w.bo, "", "", 401, `{"code":"unauthorized"}` + "\n"},
		{"the list, signed out", "GET", "/api/social/blocks", "", "", 401, `{"code":"unauthorized"}` + "\n"},
		{"yourself", "PUT", "/api/social/blocks/" + w.ana, w.ana, "", 400, `{"code":"self_block"}` + "\n"},
		{"nobody yet", "GET", "/api/social/blocks", w.ana, "", 200, "[]\n"},
		{"block", "PUT", "/api/social/blocks/" + w.bo, w.ana, "", 204, ""},
		{"the list", "GET", "/api/social/blocks", w.ana, "", 200, "[" + bo + "]\n"},
		{"the other's list", "GET", "/api/social/blocks", w.bo, "", 200, "[]\n"},
		{"who blocked", "GET", "/api/social/people/" + w.bo, w.ana, "", 200, `{"user":` + bo + `,"visibility":"private","relation":"blocked","canView":false}` + "\n"},
		{"the other", "GET", "/api/social/people/" + w.ana, w.bo, "", 200, `~"visibility":"private","relation":"none","canView":false}`},
		{"unblock first", "PUT", "/api/social/friends/" + w.bo, w.ana, "", 400, `{"code":"unblock_first"}` + "\n"},
		{"unblock", "DELETE", "/api/social/blocks/" + w.bo, w.ana, "", 204, ""},
		{"unblock again", "DELETE", "/api/social/blocks/" + w.bo, w.ana, "", 404, `{"code":"not_found"}` + "\n"},
	})
}

// The shared routes themselves pass what every app's reads have to.
func TestBlockedReads(t *testing.T) {
	socialtest.RunBlocked(t, func(t *testing.T) socialtest.BlockedFixture {
		w, n := newWorld(t), 0
		path := func(p string) func(viewer, other string) string {
			return func(viewer, other string) string {
				if p == "people" {
					return w.do(t, "GET", "/api/social/people/"+other, viewer, "").Body.String()
				}
				return w.do(t, "GET", p, viewer, "").Body.String()
			}
		}
		ok := func(method, path, by, body string) {
			if res := w.do(t, method, path, by, body); res.Code >= 300 {
				t.Fatalf("%s %s = %d", method, path, res.Code)
			}
		}
		return socialtest.BlockedFixture{
			NewPerson: func(name string, v social.Visibility) string {
				n++
				id := fmt.Sprintf("person-%d", n)
				w.repo.AddPersonWithID(id, name, v)
				if v == social.VisibilityPublic {
					ok("POST", "/api/hikes/"+w.publicItem+"/comments", id, `{"body":"Nice"}`)
				}
				return id
			},
			Befriend: func(a, b string) {
				ok("PUT", "/api/social/friends/"+a, b, "")
				ok("PUT", "/api/social/friends/"+b, a, "")
			},
			Block: func(a, b string) { ok("PUT", "/api/social/blocks/"+b, a, "") },
			Reads: []socialtest.BlockedRead{
				{Name: "profile", Read: path("people"), Names: true},
				{Name: "connections", Read: path("/api/social/connections")},
				{Name: "comments", Read: path("/api/hikes/" + w.publicItem + "/comments")},
			},
		}
	})
}
