package link

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/NeuralNexusDev/neuralnexus-api/modules/config"
	"github.com/goccy/go-json"

	"github.com/NeuralNexusDev/neuralnexus-api/modules/auth/account"
	"github.com/NeuralNexusDev/neuralnexus-api/modules/auth/session"
	"github.com/NeuralNexusDev/neuralnexus-api/modules/reqctx"
)

// -------------- Global Variables --------------

const maxCheckAuthReplyBytes = 4096

var (
	ErrInvalidAssertion         = errors.New("invalid openid assertion")
	ErrSteamOpenIDCheck         = errors.New("steam openid check_authentication error")
	ErrSteamPlayerSummaryLookup = errors.New("steam player summary lookup error")
	ErrSteamIDMismatch          = errors.New("steam player summary response steamid does not match requested")
	ErrSteamNoPlayers           = errors.New("steam player summary response contained no players")

	steamHTTPClient = &http.Client{Timeout: 10 * time.Second}

	// steamClaimedIDPattern matches the identity URL Steam returns in
	// openid.claimed_id, capturing the numeric SteamID64.
	steamClaimedIDPattern = regexp.MustCompile(`^https://steamcommunity\.com/openid/id/(\d+)$`)
)

// -------------- Structs --------------

// SteamData struct
type SteamData struct {
	SteamID64   string `json:"steamid"`
	PersonaName string `json:"personaname"`
	ProfileURL  string `json:"profileurl"`
	AvatarURL   string `json:"avatarfull"`
}

// GetID returns the platform ID
func (s *SteamData) GetID() string {
	return s.SteamID64
}

// GetUsername returns the platform username
func (s *SteamData) GetUsername() string {
	return s.PersonaName
}

// GetEmail returns the platform email - Steam never exposes one
func (s *SteamData) GetEmail() string {
	return ""
}

// GetData returns the platform data
func (s *SteamData) GetData() string {
	data, _ := json.Marshal(s)
	return string(data)
}

// CreateLinkedAccount creates a linked account
func (s *SteamData) CreateLinkedAccount(userID string) *LinkedAccount {
	return NewLinkedAccount(userID, PlatformSteam, s.PersonaName, s.SteamID64, s)
}

// -------------- Functions --------------

// VerifySteamOpenIDCallback verifies an OpenID 2.0 assertion by POSTing it
// back to Steam's own endpoint, returning the caller's SteamID64.
func VerifySteamOpenIDCallback(ctx context.Context, cfg config.Steam, apiUrl string, query url.Values) (string, error) {
	checkValues := url.Values{}
	for k, v := range query {
		if !strings.HasPrefix(k, "openid.") {
			continue
		}
		if len(v) > 1 {
			reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- repeated", k)
			return "", ErrInvalidAssertion
		}
		checkValues[k] = v
	}

	if query.Get("openid.mode") != "id_res" {
		reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- unexpected openid.mode")
		return "", ErrInvalidAssertion
	}

	matches := steamClaimedIDPattern.FindStringSubmatch(query.Get("openid.claimed_id"))
	if matches == nil {
		reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- invalid or missing openid.claimed_id")
		return "", ErrInvalidAssertion
	}
	steamID64 := matches[1]

	// check_authentication only confirms the signature is valid over
	// whatever fields openid.signed lists - it says nothing about whether
	// the fields section 10.1 requires were among them, so that has to be
	// checked separately.
	signed := strings.Split(query.Get("openid.signed"), ",")
	for _, name := range []string{"op_endpoint", "return_to", "response_nonce", "assoc_handle", "claimed_id", "identity"} {
		if name == "identity" && !query.Has("openid.identity") {
			continue
		}
		if !slices.Contains(signed, name) {
			reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- openid.signed does not cover", name)
			return "", ErrInvalidAssertion
		}
	}

	apiBase, err := url.Parse(apiUrl)
	if err != nil {
		reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- api url does not parse")
		return "", ErrInvalidAssertion
	}
	callback := apiBase.JoinPath("api", "openid")

	returnTo, err := url.Parse(query.Get("openid.return_to"))
	if err != nil {
		reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- openid.return_to does not parse")
		return "", ErrInvalidAssertion
	}

	callbackPath := "/" + strings.TrimPrefix(callback.Path, "/")
	if returnTo.Scheme != callback.Scheme || returnTo.Host != callback.Host || returnTo.Path != callbackPath {
		reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- openid.return_to is not the callback url")
		return "", ErrInvalidAssertion
	}

	returnToQuery := returnTo.Query()
	for key, values := range returnToQuery {
		if !slices.Equal(query[key], values) {
			reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- openid.return_to parameter differs from the request:", key)
			return "", ErrInvalidAssertion
		}
	}

	if !returnToQuery.Has("state") {
		reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- openid.return_to has no state")
		return "", ErrInvalidAssertion
	}

	checkValues.Set("openid.mode", "check_authentication")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.OpenIDLoginURL, strings.NewReader(checkValues.Encode()))
	if err != nil {
		panic("http.NewRequestWithContext failed although config.FromEnv sets OpenIDLoginURL to a literal URL: " + err.Error())
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := steamHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		reqctx.Log(ctx, ErrSteamOpenIDCheck.Error(), resp.Status)
		return "", ErrSteamOpenIDCheck
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCheckAuthReplyBytes+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxCheckAuthReplyBytes {
		reqctx.Log(ctx, ErrSteamOpenIDCheck.Error(), "- reply is longer than the bound")
		return "", ErrSteamOpenIDCheck
	}
	if !responseIsValid(body) {
		reqctx.Log(ctx, ErrInvalidAssertion.Error(), "- steam rejected the openid assertion")
		return "", ErrInvalidAssertion
	}

	return steamID64, nil
}

// responseIsValid reports whether Steam's check_authentication response
// body has an is_valid key/value line equal to "true", parsing it exactly
// rather than substring-matching the whole body.
func responseIsValid(body []byte) bool {
	for _, line := range strings.Split(string(body), "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), ":")
		if found && key == "is_valid" && value == "true" {
			return true
		}
	}
	return false
}

// GetSteamUser fetches the caller's public profile via the Steam Web API,
// for a persona name/avatar beyond the bare SteamID64 OpenID provides.
func GetSteamUser(ctx context.Context, cfg config.Steam, steamID64 string) (*SteamData, error) {
	reqURL := cfg.PlayerSummaryURL + "?key=" + url.QueryEscape(cfg.APIKey) + "&steamids=" + url.QueryEscape(steamID64)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		panic("http.NewRequestWithContext failed although config.FromEnv sets PlayerSummaryURL to a literal URL: " + err.Error())
	}

	resp, err := steamHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		reqctx.Log(ctx, ErrSteamPlayerSummaryLookup.Error(), resp.Status)
		return nil, ErrSteamPlayerSummaryLookup
	}

	var parsed struct {
		Response struct {
			Players []SteamData `json:"players"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	if len(parsed.Response.Players) == 0 {
		return nil, ErrSteamNoPlayers
	}
	player := &parsed.Response.Players[0]
	if player.SteamID64 != steamID64 {
		reqctx.Log(ctx, fmt.Sprintf("%v: got %q, want %q", ErrSteamIDMismatch, player.SteamID64, steamID64))
		return nil, ErrSteamIDMismatch
	}
	return player, nil
}

// ProcessSteamLogin resolves or creates an account for the given,
// already-verified Steam identity and returns a new session for it.
func ProcessSteamLogin(ctx context.Context, as account.Service, las Store, ss session.Service, user *SteamData) (*session.Session, error) {
	a, err := resolveOrCreateAccountForPlatformUser(ctx, as, las, PlatformSteam, user)
	if err != nil {
		return nil, err
	}
	sess, err := as.NewSession(ctx, a, time.Now().Add(time.Hour*24).Unix())
	if err != nil {
		return nil, err
	}
	if err = ss.AddSession(ctx, sess); err != nil {
		return nil, err
	}
	return sess, nil
}

// ProcessSteamLink links the given, already-verified Steam identity to the
// session already in r's context.
func ProcessSteamLink(r *http.Request, las Store, user *SteamData) (*session.Session, error) {
	ctx := r.Context()
	sess, ok := ctx.Value(reqctx.SessionKey).(*session.Session)
	if !ok || sess == nil {
		return nil, ErrSessionNotFound
	}
	if !sess.IsValid() {
		return nil, ErrSessionExpired
	}
	if err := linkPlatformUserToSession(ctx, las, sess.UserID, PlatformSteam, user); err != nil {
		return nil, err
	}
	return sess, nil
}
