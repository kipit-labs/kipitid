package clienttest

import (
	"net/http"

	"github.com/kipit-labs/kipitid/social"
)

// Picture is the picture the fake answers with for version, the person having it (client.User.Picture).
func Picture(version string) []byte { return []byte("jpeg " + version) }

func (k *Kipitid) picture(w http.ResponseWriter, r *http.Request) {
	version := r.PathValue("version")
	if u, ok := k.users[r.PathValue("subject")]; !ok || u.Picture != version {
		k.fail(w, social.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(Picture(version))
}
