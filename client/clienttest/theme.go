package clienttest

import "github.com/kipit-labs/kipitid/client"

// SetTheme is the look an admin has the app take from now on; the zero Theme is none.
func (k *Kipitid) SetTheme(t client.Theme) {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	k.theme = t
}
