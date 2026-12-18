package link

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/NeuralNexusDev/neuralnexus-api/modules/auth/account"
	"github.com/NeuralNexusDev/neuralnexus-api/modules/auth/session"
	"github.com/NeuralNexusDev/neuralnexus-api/modules/config"
	"github.com/NeuralNexusDev/neuralnexus-api/modules/reqctx"
	"github.com/NeuralNexusDev/neuralnexus-api/test/testutil"
	"github.com/NeuralNexusDev/neuralnexus-api/test/testutil/authtest"
	"github.com/goccy/go-json"
)

type stMockAccountService struct {
	inertAccountService
	accounts        map[string]*account.Account
	addAccountErr   error
	getByIDErr      error
	deleteErr       error
	deleteCalls     int
	addAccountCalls int
}

var _ account.Service = (*stMockAccountService)(nil)

func newSTMockAccountService() *stMockAccountService {
	return &stMockAccountService{accounts: map[string]*account.Account{}}
}

func (m *stMockAccountService) AddAccount(_ context.Context, a *account.Account) error {
	m.addAccountCalls++
	if m.addAccountErr != nil {
		return m.addAccountErr
	}
	m.accounts[a.UserID] = a
	return nil
}
func (m *stMockAccountService) GetAccountByID(_ context.Context, userID string) (*account.Account, error) {
	if m.getByIDErr != nil {
		return nil, m.getByIDErr
	}
	a, ok := m.accounts[userID]
	if !ok {
		return nil, account.ErrNotFound
	}
	return a, nil
}
func (m *stMockAccountService) UpdateAccount(_ context.Context, a *account.Account) error {
	m.accounts[a.UserID] = a
	return nil
}
func (m *stMockAccountService) DeleteAccount(_ context.Context, userID string) error {
	m.deleteCalls++
	if m.deleteErr != nil {
		return m.deleteErr
	}
	delete(m.accounts, userID)
	return nil
}

type stMockLinkAccountStore struct {
	inertLinkStore
	byPlatformID map[Platform]map[string]*LinkedAccount
	getErr       error
	addErr       error
	addCalls     int
}

var _ Store = (*stMockLinkAccountStore)(nil)

func newSTMockLinkAccountStore() *stMockLinkAccountStore {
	return &stMockLinkAccountStore{byPlatformID: map[Platform]map[string]*LinkedAccount{}}
}

func (m *stMockLinkAccountStore) AddLinkedAccountToDB(_ context.Context, la *LinkedAccount) error {
	m.addCalls++
	if m.addErr != nil {
		return m.addErr
	}
	if m.byPlatformID[la.Platform] == nil {
		m.byPlatformID[la.Platform] = map[string]*LinkedAccount{}
	}
	m.byPlatformID[la.Platform][la.PlatformID] = la
	return nil
}
func (m *stMockLinkAccountStore) GetLinkedAccountByPlatformID(_ context.Context, platform Platform, platformID string) (*LinkedAccount, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	la, ok := m.byPlatformID[platform][platformID]
	if !ok {
		return nil, account.ErrNotFound
	}
	return la, nil
}
func stRequestWithSession(session *session.Session) *http.Request {
	req := testutil.NewRequest(http.MethodGet, "/", nil)
	if session == nil {
		return req
	}
	ctx := context.WithValue(req.Context(), reqctx.SessionKey, session)
	return req.WithContext(ctx)
}

func TestST04SteamDataGetData(t *testing.T) {
	s := &SteamData{SteamID64: "76500000000000001", PersonaName: "bob", ProfileURL: "https://steamcommunity.com/id/bob", AvatarURL: "https://avatar.test/bob.png"}
	t.Run("LKS-04_GetData", func(t *testing.T) {
		data := s.GetData()
		var roundTripped SteamData
		if err := json.Unmarshal([]byte(data), &roundTripped); err != nil {
			t.Fatalf("GetData() did not round-trip as JSON: %v", err)
		}
		if roundTripped != *s {
			t.Errorf("GetData() round-trip mismatch: got %+v, want %+v", roundTripped, *s)
		}
	})
}

func validSteamQuery(claimedID string) url.Values {
	q := url.Values{}
	q.Set("openid.mode", "id_res")
	q.Set("openid.claimed_id", "https://steamcommunity.com/openid/id/"+claimedID)
	q.Set("openid.identity", "https://steamcommunity.com/openid/id/"+claimedID)
	q.Set("openid.signed", "op_endpoint,claimed_id,identity,return_to,response_nonce,assoc_handle")
	q.Set("openid.sig", "deadbeef")
	q.Set("openid.ns", "http://specs.openid.net/auth/2.0")
	q.Set("state", "test-state")
	q.Set("openid.return_to", "https://api.neuralnexus.test/api/openid?state=test-state")
	return q
}

func TestST06to12VerifySteamOpenIDCallback(t *testing.T) {
	t.Run("LKS-06_Success", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatalf("failed to parse check_authentication body: %v", err)
			}
			if got := r.PostForm.Get("openid.mode"); got != "check_authentication" {
				t.Errorf("openid.mode sent to Steam = %q, want check_authentication", got)
			}
			_, _ = w.Write([]byte("ns:http://specs.openid.net/auth/2.0\nis_valid:true\n"))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.OpenIDLoginURL = ts.URL })

		got, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, testutil.NewConfig().ApiUrl, validSteamQuery("76500000000000001"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "76500000000000001" {
			t.Errorf("VerifySteamOpenIDCallback() = %q, want %q", got, "76500000000000001")
		}
	})

	t.Run("LKS-07_WrongMode", func(t *testing.T) {
		q := validSteamQuery("76500000000000001")
		q.Set("openid.mode", "cancel")
		_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, testutil.NewConfig().ApiUrl, q)
		if !errors.Is(err, ErrInvalidAssertion) {
			t.Fatalf("expected ErrInvalidAssertion, got %v", err)
		}
	})

	t.Run("LKS-08_InvalidClaimedID", func(t *testing.T) {
		q := validSteamQuery("76500000000000001")
		q.Set("openid.claimed_id", "not-a-steam-url")
		_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, testutil.NewConfig().ApiUrl, q)
		if !errors.Is(err, ErrInvalidAssertion) {
			t.Fatalf("expected ErrInvalidAssertion, got %v", err)
		}
	})

	t.Run("LKS-09_SignedDoesNotCoverClaimedID", func(t *testing.T) {
		q := validSteamQuery("76500000000000001")
		q.Set("openid.signed", "op_endpoint,identity,return_to,response_nonce,assoc_handle")
		_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, testutil.NewConfig().ApiUrl, q)
		if !errors.Is(err, ErrInvalidAssertion) {
			t.Fatalf("expected ErrInvalidAssertion, got %v", err)
		}
	})

	t.Run("LKS-10_NetworkErrorIsNotInvalidAssertion", func(t *testing.T) {
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.OpenIDLoginURL = "http://127.0.0.1:1" })

		_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, testutil.NewConfig().ApiUrl, validSteamQuery("76500000000000001"))
		if err == nil {
			t.Fatal("expected an error")
		}
		if errors.Is(err, ErrInvalidAssertion) {
			t.Errorf("network failure should not be classified as ErrInvalidAssertion, got %v", err)
		}
	})

	t.Run("LKS-11_NonOKStatus", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.OpenIDLoginURL = ts.URL })

		_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, testutil.NewConfig().ApiUrl, validSteamQuery("76500000000000001"))
		if !errors.Is(err, ErrSteamOpenIDCheck) {
			t.Fatalf("error = %v, want %v", err, ErrSteamOpenIDCheck)
		}
		if errors.Is(err, ErrInvalidAssertion) {
			t.Errorf("non-OK status should not be classified as ErrInvalidAssertion, got %v", err)
		}
	})

	t.Run("LKS-12_RejectedByServer", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("ns:http://specs.openid.net/auth/2.0\nis_valid:false\n"))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.OpenIDLoginURL = ts.URL })

		_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, testutil.NewConfig().ApiUrl, validSteamQuery("76500000000000001"))
		if !errors.Is(err, ErrInvalidAssertion) {
			t.Fatalf("expected ErrInvalidAssertion, got %v", err)
		}
	})

	t.Run("LKS-74_RepeatedOpenIDField", func(t *testing.T) {
		for _, key := range []string{"openid.claimed_id", "openid.sig"} {
			q := validSteamQuery("76500000000000001")
			q.Add(key, "second")
			_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, testutil.NewConfig().ApiUrl, q)
			if !errors.Is(err, ErrInvalidAssertion) {
				t.Errorf("repeated %s: error = %v, want ErrInvalidAssertion", key, err)
			}
		}
	})

	t.Run("LKS-75_ForwardsOnlyOpenIDFields", func(t *testing.T) {
		var got url.Values
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseForm(); err != nil {
				t.Errorf("failed to parse check_authentication body: %v", err)
			}
			got = r.PostForm
			_, _ = w.Write([]byte("ns:http://specs.openid.net/auth/2.0\nis_valid:true\n"))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.OpenIDLoginURL = ts.URL })
		q := validSteamQuery("76500000000000001")
		q.Set("extra", "x")

		steamID, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, testutil.NewConfig().ApiUrl, q)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if steamID != "76500000000000001" {
			t.Errorf("VerifySteamOpenIDCallback() = %q, want 76500000000000001", steamID)
		}
		want := url.Values{}
		for k, v := range q {
			if strings.HasPrefix(k, "openid.") {
				want[k] = v
			}
		}
		want.Set("openid.mode", "check_authentication")
		if len(got) != len(want) {
			t.Errorf("forwarded keys = %v, want %v", got, want)
		}
		for k, v := range want {
			if len(got[k]) != 1 || got[k][0] != v[0] {
				t.Errorf("forwarded %s = %v, want %v", k, got[k], v)
			}
		}
	})

	t.Run("LKS-76_SignedMissingRequiredField", func(t *testing.T) {
		for _, missing := range []string{"op_endpoint", "return_to", "response_nonce", "assoc_handle", "claimed_id", "identity"} {
			q := validSteamQuery("76500000000000001")
			var kept []string
			for _, name := range strings.Split(q.Get("openid.signed"), ",") {
				if name != missing {
					kept = append(kept, name)
				}
			}
			q.Set("openid.signed", strings.Join(kept, ","))
			_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, testutil.NewConfig().ApiUrl, q)
			if !errors.Is(err, ErrInvalidAssertion) {
				t.Errorf("signed without %s: error = %v, want ErrInvalidAssertion", missing, err)
			}
		}
	})

	t.Run("LKS-77_NoIdentityFieldNoIdentitySigned", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("ns:http://specs.openid.net/auth/2.0\nis_valid:true\n"))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.OpenIDLoginURL = ts.URL })
		q := validSteamQuery("76500000000000001")
		q.Del("openid.identity")
		q.Set("openid.signed", "op_endpoint,claimed_id,return_to,response_nonce,assoc_handle")

		got, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, testutil.NewConfig().ApiUrl, q)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "76500000000000001" {
			t.Errorf("VerifySteamOpenIDCallback() = %q, want 76500000000000001", got)
		}
	})

	t.Run("LKS-78_ReturnToNotTheCallbackURL", func(t *testing.T) {
		tests := []struct {
			name     string
			returnTo string
			absent   bool
		}{
			{"absent", "", true},
			{"host", "https://neuralnexus.test/api/openid?state=test-state", false},
			{"scheme", "http://api.neuralnexus.test/api/openid?state=test-state", false},
			{"path", "https://api.neuralnexus.test/api/other?state=test-state", false},
		}
		for _, tc := range tests {
			q := validSteamQuery("76500000000000001")
			if tc.absent {
				q.Del("openid.return_to")
			} else {
				q.Set("openid.return_to", tc.returnTo)
			}
			_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, testutil.NewConfig().ApiUrl, q)
			if !errors.Is(err, ErrInvalidAssertion) {
				t.Errorf("%s: error = %v, want ErrInvalidAssertion", tc.name, err)
			}
		}
	})

	t.Run("LKS-79_ReturnToParameterDiffersFromRequest", func(t *testing.T) {
		tests := []struct {
			name     string
			returnTo string
		}{
			{"state", "https://api.neuralnexus.test/api/openid?state=other"},
			{"extra parameter", "https://api.neuralnexus.test/api/openid?state=test-state&x=1"},
		}
		for _, tc := range tests {
			q := validSteamQuery("76500000000000001")
			q.Set("openid.return_to", tc.returnTo)
			_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, testutil.NewConfig().ApiUrl, q)
			if !errors.Is(err, ErrInvalidAssertion) {
				t.Errorf("%s: error = %v, want ErrInvalidAssertion", tc.name, err)
			}
		}
	})

	t.Run("LKS-80_ReturnToWithoutState", func(t *testing.T) {
		q := validSteamQuery("76500000000000001")
		q.Set("openid.return_to", "https://api.neuralnexus.test/api/openid")
		_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, testutil.NewConfig().ApiUrl, q)
		if !errors.Is(err, ErrInvalidAssertion) {
			t.Fatalf("expected ErrInvalidAssertion, got %v", err)
		}
	})

	t.Run("LKS-81_UnparsableURL", func(t *testing.T) {
		q := validSteamQuery("76500000000000001")
		q.Set("openid.return_to", "%zz")
		_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, testutil.NewConfig().ApiUrl, q)
		if !errors.Is(err, ErrInvalidAssertion) {
			t.Errorf("return_to: error = %v, want ErrInvalidAssertion", err)
		}

		_, err = VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), testutil.NewConfig().Steam, "://bad", validSteamQuery("76500000000000001"))
		if !errors.Is(err, ErrInvalidAssertion) {
			t.Errorf("api url: error = %v, want ErrInvalidAssertion", err)
		}
	})

	t.Run("LKS-82_AcceptedCallbackForms", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("ns:http://specs.openid.net/auth/2.0\nis_valid:true\n"))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.OpenIDLoginURL = ts.URL })

		got, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, "https://api.neuralnexus.test/", validSteamQuery("76500000000000001"))
		if err != nil {
			t.Fatalf("trailing slash api url: unexpected error: %v", err)
		}
		if got != "76500000000000001" {
			t.Errorf("trailing slash api url: VerifySteamOpenIDCallback() = %q, want 76500000000000001", got)
		}

		q := validSteamQuery("76500000000000001")
		q.Set("x", "1")
		q.Set("openid.return_to", "https://api.neuralnexus.test/api/openid?state=test-state&x=1")
		got, err = VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, testutil.NewConfig().ApiUrl, q)
		if err != nil {
			t.Fatalf("extra parameter: unexpected error: %v", err)
		}
		if got != "76500000000000001" {
			t.Errorf("extra parameter: VerifySteamOpenIDCallback() = %q, want 76500000000000001", got)
		}
	})
	t.Run("LKS-83_ReplyBound", func(t *testing.T) {
		const head = "ns:http://specs.openid.net/auth/2.0\npad:"
		build := func(total int, tail string) string {
			return head + strings.Repeat("x", total-len(head)-len(tail)) + tail
		}

		over := build(maxCheckAuthReplyBytes+1, "\nis_valid:true")
		if len(over) != maxCheckAuthReplyBytes+1 {
			t.Fatalf("len(over) = %d, want %d", len(over), maxCheckAuthReplyBytes+1)
		}
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(over))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.OpenIDLoginURL = ts.URL })

		_, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, testutil.NewConfig().ApiUrl, validSteamQuery("76500000000000001"))
		if !errors.Is(err, ErrSteamOpenIDCheck) {
			t.Fatalf("over the bound: error = %v, want %v", err, ErrSteamOpenIDCheck)
		}
		if errors.Is(err, ErrInvalidAssertion) {
			t.Errorf("over the bound: error should not be ErrInvalidAssertion, got %v", err)
		}

		exact := build(maxCheckAuthReplyBytes, "\nis_valid:true\n")
		if len(exact) != maxCheckAuthReplyBytes {
			t.Fatalf("len(exact) = %d, want %d", len(exact), maxCheckAuthReplyBytes)
		}
		ts2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(exact))
		}))
		defer ts2.Close()
		cfg = testutil.NewConfig(func(c *config.Config) { c.Steam.OpenIDLoginURL = ts2.URL })

		got, err := VerifySteamOpenIDCallback(testutil.LogContext(context.Background()), cfg.Steam, testutil.NewConfig().ApiUrl, validSteamQuery("76500000000000001"))
		if err != nil {
			t.Fatalf("at the bound: unexpected error: %v", err)
		}
		if got != "76500000000000001" {
			t.Errorf("at the bound: VerifySteamOpenIDCallback() = %q, want 76500000000000001", got)
		}
	})
}

func TestST13to15ResponseIsValid(t *testing.T) {
	tests := []struct {
		name string
		body string
		want bool
	}{
		{"LKS-13_IsValidTrue", "ns:foo\nis_valid:true\n", true},
		{"LKS-14_IsValidFalseOrAbsent", "ns:foo\nis_valid:false\n", false},
		{"LKS-15_EmptyBody", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := responseIsValid([]byte(tc.body)); got != tc.want {
				t.Errorf("responseIsValid(%q) = %v, want %v", tc.body, got, tc.want)
			}
		})
	}
}

func TestST16to22GetSteamUser(t *testing.T) {
	t.Run("LKS-16_Success", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"response":{"players":[{"steamid":"76500000000000001","personaname":"bob","profileurl":"https://steamcommunity.com/id/bob","avatarfull":"https://avatar.test/bob.png"}]}}`))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.PlayerSummaryURL = ts.URL + "/" })

		got, err := GetSteamUser(testutil.LogContext(context.Background()), cfg.Steam, "76500000000000001")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.SteamID64 != "76500000000000001" || got.PersonaName != "bob" {
			t.Errorf("GetSteamUser() = %+v, want steamid=76500000000000001 personaname=bob", got)
		}
	})

	t.Run("LKS-18_NetworkError", func(t *testing.T) {
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.PlayerSummaryURL = "http://127.0.0.1:1/" })

		_, err := GetSteamUser(testutil.LogContext(context.Background()), cfg.Steam, "76500000000000001")
		if err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("LKS-19_NonOKStatus", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.PlayerSummaryURL = ts.URL + "/" })

		_, err := GetSteamUser(testutil.LogContext(context.Background()), cfg.Steam, "76500000000000001")
		if !errors.Is(err, ErrSteamPlayerSummaryLookup) {
			t.Fatalf("error = %v, want %v", err, ErrSteamPlayerSummaryLookup)
		}
	})

	t.Run("LKS-20_MalformedJSON", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{not-json`))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.PlayerSummaryURL = ts.URL + "/" })

		_, err := GetSteamUser(testutil.LogContext(context.Background()), cfg.Steam, "76500000000000001")
		if err == nil {
			t.Fatal("expected a decode error")
		}
	})

	t.Run("LKS-21_NoPlayersReturned", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"response":{"players":[]}}`))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.PlayerSummaryURL = ts.URL + "/" })

		_, err := GetSteamUser(testutil.LogContext(context.Background()), cfg.Steam, "76500000000000001")
		if !errors.Is(err, ErrSteamNoPlayers) {
			t.Fatalf("GetSteamUser() error = %v, want %v", err, ErrSteamNoPlayers)
		}
	})

	t.Run("LKS-22_MismatchedSteamID", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"response":{"players":[{"steamid":"76500000000000099","personaname":"bob"}]}}`))
		}))
		defer ts.Close()
		cfg := testutil.NewConfig(func(c *config.Config) { c.Steam.PlayerSummaryURL = ts.URL + "/" })

		_, err := GetSteamUser(testutil.LogContext(context.Background()), cfg.Steam, "76500000000000001")
		if !errors.Is(err, ErrSteamIDMismatch) {
			t.Fatalf("error = %v, want %v", err, ErrSteamIDMismatch)
		}
	})
}

func TestST23to25ProcessSteamLogin(t *testing.T) {
	user := &SteamData{SteamID64: "76500000000000001", PersonaName: "bob"}

	t.Run("LKS-23_CreatesAccount", func(t *testing.T) {
		as := newSTMockAccountService()
		las := newSTMockLinkAccountStore()
		ss := &authtest.FakeSessionService{}

		session, err := ProcessSteamLogin(context.Background(), as, las, ss, user)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if session == nil {
			t.Fatal("expected a non-nil session")
		}
		if len(session.Permissions) != 1 || session.Permissions[0] != "stub:perm" {
			t.Errorf("Permissions = %v, want those the account service built", session.Permissions)
		}
		if len(ss.Added) != 1 {
			t.Errorf("ss.AddSession called %d times, want 1", len(ss.Added))
		}
		if as.addAccountCalls != 1 {
			t.Errorf("as.AddAccount called %d times, want 1", as.addAccountCalls)
		}
	})

	t.Run("LKS-24_AccountResolutionFails", func(t *testing.T) {
		as := newSTMockAccountService()
		as.addAccountErr = testutil.ErrDBDown
		las := newSTMockLinkAccountStore()
		ss := &authtest.FakeSessionService{}

		_, err := ProcessSteamLogin(context.Background(), as, las, ss, user)
		if err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("LKS-25_AddSessionFails", func(t *testing.T) {
		as := newSTMockAccountService()
		las := newSTMockLinkAccountStore()
		ss := &authtest.FakeSessionService{AddSessionErr: testutil.ErrDBDown}

		_, err := ProcessSteamLogin(context.Background(), as, las, ss, user)
		if err == nil {
			t.Fatal("expected an error")
		}
	})
}

func TestST26to29ProcessSteamLink(t *testing.T) {
	user := &SteamData{SteamID64: "76500000000000001", PersonaName: "bob"}

	t.Run("LKS-26_LinksToSession", func(t *testing.T) {
		las := newSTMockLinkAccountStore()
		session := &session.Session{ID: "sess-1", UserID: "user-1", ExpiresAt: time.Now().Add(time.Hour).Unix()}
		req := stRequestWithSession(session)

		got, err := ProcessSteamLink(req, las, user)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != session {
			t.Errorf("ProcessSteamLink() returned a different session than the one supplied")
		}
		if las.addCalls != 1 {
			t.Errorf("AddLinkedAccountToDB called %d times, want 1", las.addCalls)
		}
	})

	t.Run("LKS-29_AlreadyLinkedToDifferentAccountRejected", func(t *testing.T) {
		las := newSTMockLinkAccountStore()
		las.byPlatformID[PlatformSteam] = map[string]*LinkedAccount{
			user.SteamID64: {UserID: "other-user", Platform: PlatformSteam, PlatformID: user.SteamID64},
		}
		session := &session.Session{ID: "sess-1", UserID: "user-1", ExpiresAt: time.Now().Add(time.Hour).Unix()}
		req := stRequestWithSession(session)

		_, err := ProcessSteamLink(req, las, user)
		if !errors.Is(err, ErrPlatformAlreadyLinkedToDifferentAccount) {
			t.Fatalf("ProcessSteamLink() error = %v, want ErrPlatformAlreadyLinkedToDifferentAccount", err)
		}
	})
}
