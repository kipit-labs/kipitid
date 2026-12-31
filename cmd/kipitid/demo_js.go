package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"syscall/js"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
)

// The website's demo: this server built for the browser (make demo), its database in the tab's memory. It answers the
// requests web/app/src/demo hands it instead of listening.

func init() { demo = serveDemo }

// serveDemo calls the page's kipitReady(handle) once it can answer; handle(method, url, headers, body) is a promise
// of {status, headers, body}. The page's own address and settings are in the environment.
func serveDemo() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.Version = version
	cfg.HashCost = 4 // bcrypt's lowest: the passwords are made up, and a browser is slow at it
	http.DefaultTransport = offline{}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	ctx := context.Background()
	st, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	device := make([]byte, 32)
	_, _ = rand.Read(device)
	handler, _, err := wire(ctx, cfg, st, nil, device, time.Now, log)
	if err != nil {
		return err
	}
	jars := map[string]http.CookieJar{}
	handle := js.FuncOf(func(_ js.Value, args []js.Value) any {
		return js.Global().Get("Promise").New(js.FuncOf(func(_ js.Value, settle []js.Value) any {
			go func() {
				res, err := respond(ctx, handler, jars, args)
				if err != nil {
					settle[1].Invoke(err.Error())
					return
				}
				settle[0].Invoke(res)
			}()
			return nil
		}))
	})
	js.Global().Call("kipitReady", handle)
	select {}
}

// browserHeader names whose browser a request is from, "" the visitor's: the made-up people have theirs, each with
// its cookies.
const browserHeader = "Demo-Browser"

func respond(ctx context.Context, h http.Handler, jars map[string]http.CookieJar, args []js.Value) (js.Value, error) {
	u, err := url.Parse(args[1].String())
	if err != nil {
		return js.Value{}, err
	}
	body := make([]byte, args[3].Length())
	js.CopyBytesToGo(body, args[3])
	req := httptest.NewRequestWithContext(ctx, args[0].String(), u.String(), bytes.NewReader(body))
	for i := range args[2].Length() {
		req.Header.Add(args[2].Index(i).Index(0).String(), args[2].Index(i).Index(1).String())
	}
	req.Header.Set("Origin", u.Scheme+"://"+u.Host)
	// The browser keeps no cookie of an answer made by a page.
	jar := jars[req.Header.Get(browserHeader)]
	if jar == nil {
		if jar, err = cookiejar.New(nil); err != nil {
			return js.Value{}, err
		}
		jars[req.Header.Get(browserHeader)] = jar
	}
	for _, c := range jar.Cookies(u) {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	defer res.Body.Close()
	jar.SetCookies(u, res.Cookies())
	res.Header.Del("Set-Cookie")

	headers := []any{}
	for k, vs := range res.Header {
		for _, v := range vs {
			headers = append(headers, []any{k, v})
		}
	}
	out := js.Global().Get("Uint8Array").New(rec.Body.Len())
	js.CopyBytesToJS(out, rec.Body.Bytes())
	return js.ValueOf(map[string]any{"status": res.StatusCode, "headers": headers, "body": out}), nil
}

// demoIssuer is the made-up outside provider (web/app/src/demo/seed.ts).
const demoIssuer = "https://login.example.org"

// offline is the way out of a server in a tab: there is none. It answers for the made-up provider alone, whose
// configuration kipitid reads before adding it.
type offline struct{}

func (offline) RoundTrip(r *http.Request) (*http.Response, error) {
	path, ok := strings.CutPrefix(r.URL.String(), demoIssuer)
	if !ok || path != "/.well-known/openid-configuration" {
		return nil, errors.New("the demo makes no request")
	}
	doc, err := json.Marshal(map[string]string{"issuer": demoIssuer, "authorization_endpoint": demoIssuer + "/authorize",
		"token_endpoint": demoIssuer + "/token", "jwks_uri": demoIssuer + "/keys"})
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(bytes.NewReader(doc)), Request: r}, nil
}
