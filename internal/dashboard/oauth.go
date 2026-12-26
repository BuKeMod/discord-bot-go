package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"personal-discord-bot/internal/config"
)

type oauthGuild struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type oauthClient struct {
	clientID, secret, redirect, api, authorize string
	client                                     *http.Client
}

func newOAuth(id, secret, redirect string) *oauthClient {
	return &oauthClient{clientID: id, secret: secret, redirect: redirect, api: "https://discord.com/api/v10", authorize: "https://discord.com/oauth2/authorize", client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (o *oauthClient) authorizeURL(state string) string {
	q := url.Values{"client_id": {o.clientID}, "redirect_uri": {o.redirect}, "response_type": {"code"}, "scope": {"identify guilds"}, "state": {state}}
	return o.authorize + "?" + q.Encode()
}
func (o *oauthClient) request(ctx context.Context, method, path, token string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, o.api+path, body)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := o.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("Discord API request failed")
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}
func (o *oauthClient) identity(ctx context.Context, code string) (string, []oauthGuild, error) {
	form := url.Values{"client_id": {o.clientID}, "client_secret": {o.secret}, "grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {o.redirect}}
	var token struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
	if err := o.request(ctx, "POST", "/oauth2/token", "", strings.NewReader(form.Encode()), &token); err != nil {
		return "", nil, err
	}
	if token.AccessToken == "" || !strings.EqualFold(token.TokenType, "Bearer") {
		return "", nil, errors.New("invalid OAuth token")
	}
	var user struct {
		ID string `json:"id"`
	}
	if err := o.request(ctx, "GET", "/users/@me", token.AccessToken, nil, &user); err != nil {
		return "", nil, err
	}
	if !config.Snowflake(user.ID) {
		return "", nil, errors.New("invalid user")
	}
	var result []oauthGuild
	after := ""
	for page := 0; page < 20; page++ {
		path := "/users/@me/guilds?limit=200"
		if after != "" {
			path += "&after=" + url.QueryEscape(after)
		}
		var guilds []oauthGuild
		if err := o.request(ctx, "GET", path, token.AccessToken, nil, &guilds); err != nil {
			return "", nil, err
		}
		for _, g := range guilds {
			if !config.Snowflake(g.ID) {
				return "", nil, errors.New("invalid guild")
			}
			result = append(result, g)
		}
		if len(guilds) < 200 {
			return user.ID, result, nil
		}
		next := guilds[len(guilds)-1].ID
		if next == after {
			return "", nil, errors.New("invalid guild pagination")
		}
		after = next
	}
	return "", nil, fmt.Errorf("too many guilds")
}
