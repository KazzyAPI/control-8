package sso

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/oauth2"
)

// teamsPerPage is the most that GitHub returns at once.
const teamsPerPage = 100

// gitHub signs people in with github.com or GitHub Enterprise. GitHub gives people no ID token: who somebody is comes from its API.
type gitHub struct {
	Config
	client *http.Client
}

func (g *gitHub) settings() (*oauth2.Config, []oauth2.AuthCodeOption, error) {
	scopes := g.Scopes
	if len(scopes) == 0 {
		scopes = []string{"read:org"}
	}
	endpoint := oauth2.Endpoint{AuthURL: g.Issuer + "/authorize", TokenURL: g.Issuer + "/access_token", AuthStyle: oauth2.AuthStyleInParams}
	return &oauth2.Config{ClientID: g.ClientID, ClientSecret: g.ClientSecret, Endpoint: endpoint, RedirectURL: g.RedirectURL, Scopes: scopes},
		[]oauth2.AuthCodeOption{oauth2.SetAuthURLParam("allow_signup", "false")}, nil
}

// api is the address of the API that belongs to the sign-in: github.com and the clouds of ghe.com have a host for it, a server of its own
// has a path.
func (g *gitHub) api() string {
	home := strings.TrimSuffix(g.Issuer, gitHubPath)
	scheme, host, _ := strings.Cut(home, "://")
	if host == "github.com" || strings.HasSuffix(host, ".ghe.com") {
		return scheme + "://api." + host
	}
	return home + "/api/v3"
}

// person is known by the number of the account, because a name on GitHub can change hands.
func (g *gitHub) person(ctx context.Context, t *oauth2.Token, _ string) (Person, error) {
	type account struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	user, err := get[account](ctx, g.client, t, g.api()+"/user")
	if err == nil && (user.ID == 0 || user.Login == "") {
		err = errors.New("GitHub did not say who signed in")
	}
	if err != nil {
		return Person{}, &Failure{InvalidToken, err}
	}
	groups, err := g.groups(ctx, t)
	if err != nil {
		return Person{}, &Failure{GroupsUnavailable, err}
	}
	return Person{Issuer: g.Issuer, Subject: strconv.FormatInt(user.ID, 10), Email: user.Email, Name: called(user.Name, user.Login), Groups: groups}, nil
}

// groups returns the configured organizations that the person is an active member of, and their teams as organization/team. All are in
// lower case, because GitHub does not tell cases apart.
func (g *gitHub) groups(ctx context.Context, t *oauth2.Token) ([]string, error) {
	type membership struct {
		State string `json:"state"`
	}
	type team struct {
		Slug         string `json:"slug"`
		Organization struct {
			Login string `json:"login"`
		} `json:"organization"`
	}
	var groups []string
	for _, organization := range g.Organizations {
		m, err := get[membership](ctx, g.client, t, g.api()+"/user/memberships/orgs/"+url.PathEscape(organization))
		var no *refusal
		switch {
		case errors.As(err, &no) && no.status == http.StatusNotFound:
		case err != nil:
			return nil, err
		case m.State == "active":
			groups = append(groups, strings.ToLower(organization))
		}
	}
	for page := 1; ; page++ {
		teams, err := get[[]team](ctx, g.client, t, fmt.Sprintf("%s/user/teams?per_page=%d&page=%d", g.api(), teamsPerPage, page))
		if err != nil {
			return nil, err
		}
		for _, one := range teams {
			groups = append(groups, strings.ToLower(one.Organization.Login+"/"+one.Slug))
		}
		if len(teams) < teamsPerPage {
			return groups, nil
		}
	}
}
