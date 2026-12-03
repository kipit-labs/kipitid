package accountstest

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// NoSecrets fails t when u, the app's user type as the account routes send it to its owner and to admins, shows a
// secret: a JSON key named PasswordHash or TOTPSecret, or one of the app's secret fields (secret, Go field names),
// or the value of any of these fields. Fill them in u, so a value sent under another name is caught too.
func NoSecrets(t testing.TB, u any, secret ...string) {
	t.Helper()
	out, err := json.Marshal(u)
	if err != nil {
		t.Errorf("marshal %T: %v", u, err)
		return
	}
	names := append([]string{"PasswordHash", "TOTPSecret"}, secret...)
	var doc any
	_ = json.Unmarshal(out, &doc)
	for _, k := range keys(doc, nil) {
		for _, n := range names {
			if squash(k) == squash(n) {
				t.Errorf("%T sends %s as %q", u, n, k)
			}
		}
	}
	v := reflect.Indirect(reflect.ValueOf(u))
	if v.Kind() != reflect.Struct {
		return
	}
	for _, n := range names {
		f := v.FieldByName(n)
		if !f.IsValid() || f.Kind() != reflect.String || f.String() == "" {
			continue
		}
		quoted, _ := json.Marshal(f.String())
		if bytes.Contains(out, quoted[1:len(quoted)-1]) {
			t.Errorf("%T sends the value of %s", u, n)
		}
	}
}

// keys are every object key in doc, nested ones too.
func keys(doc any, out []string) []string {
	switch d := doc.(type) {
	case map[string]any:
		for k, v := range d {
			out = keys(v, append(out, k))
		}
	case []any:
		for _, v := range d {
			out = keys(v, out)
		}
	}
	return out
}

func squash(name string) string {
	return strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(name))
}
