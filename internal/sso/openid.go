package sso

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	google       = "https://accounts.google.com"
	googleScope  = "https://www.googleapis.com/auth/cloud-identity.groups.readonly"
	googleGroups = "https://cloudidentity.googleapis.com/v1/groups/-/memberships:searchDirectGroups"
)

// openID is a provider that speaks OpenID Connect.
type openID struct {
	Config
	client *http.Client
	issuer Issuer
}

// offer is what a provider says about itself beyond what the library reads.
type offer struct {
	Scopes []string `json:"scopes_supported"`
	// Graph is the host of Microsoft Graph. Only Microsoft names one, and each of its clouds has its own.
	Graph string `json:"msgraph_host"`
}

func (o *openID) lookup() (*oidc.Provider, offer, error) {
	var on offer
	p, err := o.issuer.Lookup(o.Issuer)
	if err == nil {
		err = p.Claims(&on)
	}
	if err != nil {
		return nil, on, &Failure{Unavailable, err}
	}
	return p, on, nil
}

// settings tells Google which accounts to offer, so that nobody picks their private one by accident.
func (o *openID) settings() (*oauth2.Config, []oauth2.AuthCodeOption, error) {
	p, on, err := o.lookup()
	if err != nil {
		return nil, nil, err
	}
	var extra []oauth2.AuthCodeOption
	if o.Issuer == google && len(o.Organizations) == 1 {
		extra = append(extra, oauth2.SetAuthURLParam("hd", o.Organizations[0]))
	}
	return &oauth2.Config{ClientID: o.ClientID, ClientSecret: o.ClientSecret, Endpoint: p.Endpoint(), RedirectURL: o.RedirectURL, Scopes: o.scopes(on)}, extra, nil
}

// scopes is what to ask for. Many providers refuse a sign-in with a scope that they do not know, so groups is left out where the provider
// has no such scope (AUTH-001).
func (o *openID) scopes(on offer) []string {
	if len(o.Scopes) > 0 {
		return o.Scopes
	}
	scopes := []string{oidc.ScopeOpenID, "profile", "email"}
	switch {
	case o.Issuer == google:
		return append(scopes, googleScope)
	case on.Graph != "":
		return append(scopes, "User.Read")
	case on.Scopes == nil || slices.Contains(on.Scopes, "groups"):
		return append(scopes, "groups")
	}
	return scopes
}

// person verifies the ID token: its signature, issuer, audience, expiry and nonce (AUTH-002).
func (o *openID) person(ctx context.Context, t *oauth2.Token, nonce string) (Person, error) {
	p, on, err := o.lookup()
	if err != nil {
		return Person{}, err
	}
	raw, _ := t.Extra("id_token").(string)
	token, err := p.Verifier(&oidc.Config{ClientID: o.ClientID}).Verify(ctx, raw)
	if err == nil && subtle.ConstantTimeCompare([]byte(token.Nonce), []byte(nonce)) != 1 {
		err = errors.New("the nonce does not match")
	}
	var c claims
	if err == nil {
		err = token.Claims(&c)
	}
	if err != nil {
		return Person{}, &Failure{InvalidToken, err}
	}
	groups, err := o.groups(ctx, p, on, t, token.Subject, c)
	if err != nil {
		return Person{}, &Failure{GroupsUnavailable, err}
	}
	name := called(c.text("name"), c.text("preferred_username", "email", "sub"))
	who := Person{Issuer: token.Issuer, Subject: token.Subject, Email: c.text("email"), Name: name, Groups: groups}
	if o.Issuer == google {
		who.Issuer = google
	}
	return who, nil
}

// groups finds the groups of a person wherever the provider keeps them (AUTH-003): in the ID token, at the user info address, or behind
// an API. A provider that cannot be asked is an error, because the person would silently lose their roles.
func (o *openID) groups(ctx context.Context, p *oidc.Provider, on offer, t *oauth2.Token, subject string, c claims) ([]string, error) {
	_, inToken := c[o.GroupsClaim]
	switch {
	case o.Issuer == google:
		return o.googleGroups(ctx, t, c)
	case inToken:
	case on.Graph != "":
		if left := c["_claim_names"]; left != nil || c["hasgroups"] != nil {
			return o.microsoftGroups(ctx, on.Graph, t)
		}
	case p.UserInfoEndpoint() != "":
		if err := c.addUserInfo(ctx, p, t, subject); err != nil {
			return nil, err
		}
	}
	return c.names(o.GroupsClaim), nil
}

// googleGroups returns the Workspace domain of a person, which counts as a group of everybody in it, and the addresses of their Google
// groups. Somebody from outside the organizations has none, whatever group of theirs they are in.
func (o *openID) googleGroups(ctx context.Context, t *oauth2.Token, c claims) ([]string, error) {
	domain := c.text("hd")
	if !slices.ContainsFunc(o.Organizations, func(own string) bool { return strings.EqualFold(own, domain) }) {
		return nil, nil
	}
	type memberships struct {
		Memberships []struct {
			Group struct {
				ID string `json:"id"`
			} `json:"groupKey"`
		} `json:"memberships"`
		Next string `json:"nextPageToken"`
	}
	member := strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(c.text("email"))
	query := url.Values{"query": {"member_key_id == '" + member + "' && 'cloudidentity.googleapis.com/groups.discussion_forum' in labels"}}
	groups := []string{domain}
	for {
		page, err := get[memberships](ctx, o.client, t, googleGroups+"?"+query.Encode())
		if err != nil {
			return nil, err
		}
		for _, m := range page.Memberships {
			groups = append(groups, m.Group.ID)
		}
		if page.Next == "" {
			return groups, nil
		}
		query.Set("pageToken", page.Next)
	}
}

// microsoftGroups asks Microsoft Graph for the ids of the groups, because Entra leaves them out of the token of a person who is in more
// than 200.
func (o *openID) microsoftGroups(ctx context.Context, host string, t *oauth2.Token) ([]string, error) {
	type objects struct {
		Value []struct {
			Type string `json:"@odata.type"`
			ID   string `json:"id"`
		} `json:"value"`
		Next string `json:"@odata.nextLink"`
	}
	graph := "https://" + host + "/"
	var groups []string
	for next := graph + "v1.0/me/transitiveMemberOf?$select=id&$top=999"; next != ""; {
		if !strings.HasPrefix(next, graph) {
			return nil, errors.New("the list of groups goes on at another address")
		}
		page, err := get[objects](ctx, o.client, t, next)
		if err != nil {
			return nil, err
		}
		for _, v := range page.Value {
			if v.Type == "#microsoft.graph.group" {
				groups = append(groups, v.ID)
			}
		}
		next = page.Next
	}
	return groups, nil
}

// claims are what a provider says about a person.
type claims map[string]json.RawMessage

// text returns the first of the named claims that has some text in it.
func (c claims) text(names ...string) string {
	for _, name := range names {
		var text string
		if json.Unmarshal(c[name], &text) == nil && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

// names reads a claim that lists names. Some providers send a single name without the list, and some an object with the names as its
// keys. Anything else is no names.
func (c claims) names(name string) []string {
	var list []string
	if json.Unmarshal(c[name], &list) == nil && list != nil {
		return list
	}
	if one := c.text(name); one != "" {
		return []string{one}
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(c[name], &keys) != nil {
		return nil
	}
	return slices.Sorted(maps.Keys(keys))
}

// addUserInfo adds the claims that the provider only gives at its user info address. The answer has to be about the same person, or an
// access token that was swapped could lend somebody the groups of another.
func (c claims) addUserInfo(ctx context.Context, p *oidc.Provider, t *oauth2.Token, subject string) error {
	info, err := p.UserInfo(ctx, oauth2.StaticTokenSource(t))
	if err != nil {
		return err
	}
	if info.Subject != subject {
		return errors.New("the user info is about somebody else")
	}
	var more claims
	if err := info.Claims(&more); err != nil {
		return err
	}
	for name, value := range more {
		if _, ok := c[name]; !ok {
			c[name] = value
		}
	}
	return nil
}
