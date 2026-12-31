package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// ErrNotKipitid is a provider without kipitid's sync (no kipitid_changes_endpoint): it only signs people in.
var ErrNotKipitid = errors.New("the provider isn't kipitid: no shared people or friends")

// IsKipitid says whether the provider is kipitid, by its discovery document: with kipitid, people and friends come
// from it; with any other provider, the app keeps its own.
func (c *Client) IsKipitid(ctx context.Context) (bool, error) {
	_, err := c.apiBase(ctx)
	if errors.Is(err, ErrNotKipitid) {
		return false, nil
	}
	return err == nil, err
}

// maxBody is how much of an answer of kipitid's the client reads: a snapshot of a big world fits.
var maxBody int64 = 64 << 20

// apiBase is kipitid's /api/v1, from its kipitid_changes_endpoint, which must be on the issuer's scheme and host:
// the app sends its secret there.
func (c *Client) apiBase(ctx context.Context) (string, error) {
	p, err := c.provider(ctx)
	if err != nil {
		return "", err
	}
	var meta struct {
		Changes string `json:"kipitid_changes_endpoint"`
	}
	if err := p.oidc.Claims(&meta); err != nil || meta.Changes == "" {
		return "", ErrNotKipitid
	}
	at, err := url.Parse(meta.Changes)
	iss, _ := url.Parse(c.cfg.Issuer)
	if err != nil || at.Scheme != iss.Scheme || at.Host != iss.Host || !strings.HasSuffix(at.Path, "/changes") {
		return "", fmt.Errorf("kipitid_changes_endpoint %q isn't the issuer's: the app's secret goes nowhere else", meta.Changes)
	}
	return strings.TrimSuffix(meta.Changes, "/changes"), nil
}

// call sends in (JSON, when not nil) to kipitid's path under /api/v1 with the app's client credentials, and reads
// the answer into out (JSON, or as it is into a *[]byte). kipitid refusing is an *APIError, or social's error of that kind.
func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	base, err := c.apiBase(ctx)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	if in != nil {
		_ = json.NewEncoder(&body).Encode(in)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, &body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.SetBasicAuth(c.cfg.ClientID, c.cfg.ClientSecret) // as is: kipitid reads the apps' API credentials unescaped
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer res.Body.Close()
	answer := io.LimitReader(res.Body, maxBody)
	if res.StatusCode >= 300 {
		e := &APIError{Status: res.StatusCode, Message: res.Status}
		_ = json.NewDecoder(answer).Decode(e)
		for _, se := range spaces.Errors {
			if e.Code == se.Code {
				return se
			}
		}
		switch {
		case e.Code == social.CodeSelfFriend:
			return social.ErrSelfFriend
		case e.Code == social.CodeSelfBlock:
			return social.ErrSelfBlock
		case e.Code == social.CodeUnblockFirst:
			return social.ErrUnblockFirst
		case res.StatusCode == http.StatusNotFound:
			return fmt.Errorf("%w: %w", social.ErrNotFound, e)
		case res.StatusCode == http.StatusConflict:
			return fmt.Errorf("%w: %w", social.ErrConflict, e)
		}
		return e
	}
	switch raw := out.(type) {
	case nil:
		return nil
	case *[]byte:
		if *raw, err = io.ReadAll(answer); err != nil {
			return fmt.Errorf("%w: %s %s: %w", ErrUnavailable, method, path, err)
		}
		return nil
	}
	if err := json.NewDecoder(answer).Decode(out); err != nil {
		return fmt.Errorf("%w: %s %s: %w", ErrUnavailable, method, path, err)
	}
	return nil
}

// AddFriend sends from's friend request to to, or accepts to's (subjects). The app applies the friendship from the
// sync, like any change.
func (c *Client) AddFriend(ctx context.Context, from, to string) (social.Relation, error) {
	var r social.RelationReply
	err := c.call(ctx, http.MethodPost, "/friendships", FriendshipRequest{From: from, To: to}, &r)
	return r.Relation, err
}

// AcceptFriend accepts to's request to from; social.ErrNotFound without one.
func (c *Client) AcceptFriend(ctx context.Context, from, to string) error {
	return c.call(ctx, http.MethodPost, "/friendships/accept", FriendshipRequest{From: from, To: to}, nil)
}

// RemoveFriend unfriends, cancels from's request or declines to's; social.ErrNotFound without a friendship.
func (c *Client) RemoveFriend(ctx context.Context, from, to string) error {
	return c.call(ctx, http.MethodDelete, "/friendships", FriendshipRequest{From: from, To: to}, nil)
}

// ImportFriendships pushes the app's friendships and blocks between linked users to kipitid, once on its first sync, and for
// each person as they link: kipitid merges them (accepted wins over pending, pending both ways is accepted), skipping
// pairs both of whose users the app imported already, and says how many it changed. req.Done and req.Linked say
// whose friendships it completes, and who was just linked (ImportRequest).
func (c *Client) ImportFriendships(ctx context.Context, req ImportRequest) (int, error) {
	var r ImportReply
	err := c.call(ctx, http.MethodPost, "/import/friendships", req, &r)
	return r.Merged, err
}
