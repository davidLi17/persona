package github

import (
	"cmp"
	"context"
	"net/url"
)

// avatarRef is login's avatar as a media ref ("avatar:<login>:<version>", the version GitHub's avatar address
// carries), "" without a login or an address. The address is kept for Media under ctx's bound account epoch;
// one it does not know (the hub started or switched accounts since) it asks GitHub for by the login.
func (c *Connector) avatarRef(ctx context.Context, login, address string) string {
	if login == "" || address == "" {
		return ""
	}
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	if ctx != nil {
		if epoch, bound := boundEpoch(ctx); bound {
			c.etags.putAvatar(epoch, login, address)
		}
	}
	return "avatar:" + login + ":" + cmp.Or(u.Query().Get("v"), "1")
}
