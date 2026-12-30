package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
	"github.com/Mag1cFall/AIStudio2API/internal/chromeauth"
)

type accountLoginFunc func(context.Context, aistudio.IsolatedLoginRequest) (aistudio.IsolatedLoginResult, error)

func (login accountLoginFunc) Login(ctx context.Context, request aistudio.IsolatedLoginRequest) (aistudio.IsolatedLoginResult, error) {
	return login(ctx, request)
}

func TestAuthRetryUsesCurrentSharedProxy(t *testing.T) {
	var shared atomic.Pointer[string]
	const initial = "http://localhost:1"
	refresher := &authRuntimeRefresher{}
	workers := &accountWorkerManager{}
	service := &trackedService{sharedGlobalProxy: &shared, workers: workers, refresher: refresher}
	account := &aistudio.Account{Config: accountTestConfig("fixture")}
	for _, proxy := range []string{initial, "http://localhost:2", ""} {
		if err := service.setSharedGlobalProxy(proxy); err != nil {
			t.Fatal(err)
		}
		if got := account.EffectiveProxy(refresher.currentGlobalProxy()); got != proxy || workers.currentGlobalProxy() != proxy || service.currentCamoufoxProxy() != proxy {
			t.Fatalf("runtime, workers and auth refresh must agree on effective proxy %q; auth got %q", proxy, got)
		}
	}
}

func TestCookieAuthUserUpdatePreservesConcurrentEnabledChange(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "enable", true: "disable"}[enabled], func(t *testing.T) {
			admin := newAccountTestAdmin(t)
			state, err := aistudio.ParseCookieImport("SAPISID=fixture; __Secure-1PAPISID=one; __Secure-3PAPISID=three")
			if err != nil {
				t.Fatal(err)
			}
			cfg := accountTestConfig("user@example.test")
			cfg.AuthUser, cfg.Enabled = 2, enabled
			created, err := admin.addAccount(t.Context(), cfg, state, "", "")
			if err != nil {
				t.Fatal(err)
			}
			lease, err := admin.pool.AcquireAccount(t.Context(), created.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Release()
			err = setCookieAuthUser(lease, 0, func(account *aistudio.Account, pending aistudio.AccountConfig) (*accountWorkerUpdate, error) {
				if _, err := admin.pool.SetEnabled(account.ID, !enabled); err != nil {
					return nil, err
				}
				return admin.workers.prepareUpdate(account, pending)
			})
			if err != nil {
				t.Fatal(err)
			}
			current := lease.Config()
			loaded, err := admin.store.Load()
			if err != nil || len(loaded) != 1 || current.AuthUser != 0 || current.Enabled == enabled || loaded[0].Config != current {
				t.Fatalf("authentication update overwrote the concurrent enabled change: config=%+v error=%v", current, err)
			}
			if enabled && lease.Account().State != aistudio.AccountDisabled {
				t.Fatal("disabled account became schedulable after authentication update")
			}
		})
	}
}

func TestBoundCookieRefreshUpdatesStoredStateAndWorker(t *testing.T) {
	admin := newAccountTestAdmin(t)
	state, err := aistudio.ParseCookieImport("SAPISID=fixture; __Secure-1PAPISID=one; __Secure-3PAPISID=three; __Secure-1PSIDRTS=old-fixture")
	if err != nil {
		t.Fatal(err)
	}
	state.Cookies[3].Expires = float64(time.Now().Add(30 * time.Second).Unix())
	session := &aistudio.BoundSession{ID: "fixture-session", RefreshURL: "https://accounts.google.com/RotateBoundCookies", Credentials: []string{"__Secure-1PSIDRTS"}}
	state.SetAuthExtension(aistudio.AuthExtension{
		Source: aistudio.AuthSource{Browser: "chrome", Email: "user@example.test"},
		OAuth:  &aistudio.ChromeOAuthMaterial{RefreshToken: "fixture-oauth"}, Bound: session,
	})
	created, err := admin.addAccount(t.Context(), accountTestConfig("user@example.test"), state, "", "")
	if err != nil {
		t.Fatal(err)
	}
	lease, err := admin.pool.AcquireAccount(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	ctx := aistudio.ContextWithAccountLease(t.Context(), lease)
	headers := []string{"__Secure-1PSIDRTS=fresh-fixture; Domain=.google.com; Path=/; Secure; Max-Age=3600"}
	rotations, merges := 0, 0
	refresher := &authRuntimeRefresher{
		pool: admin.pool,
		rotate: func(_ context.Context, _ aistudio.StorageState, extension aistudio.AuthExtension, _ string) ([]string, error) {
			rotations++
			if extension.Bound == nil || extension.Bound.ID != session.ID || extension.OAuth == nil {
				t.Fatal("DBSC refresh lost the source authentication material")
			}
			return headers, nil
		},
		mergeWorker: func(_ context.Context, id string, values []string, address string) error {
			merges++
			if id != created.ID || !reflect.DeepEqual(values, headers) || address != session.RefreshURL {
				t.Fatal("DBSC refresh did not update the same account's Worker")
			}
			return nil
		},
	}
	for range 2 {
		if err := refresher.ensureBound(ctx); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := aistudio.LoadStorageState(lease.Account().StoragePath)
	if err != nil {
		t.Fatal(err)
	}
	value, _ := stored.CookieValue("__Secure-1PSIDRTS", session.RefreshURL, time.Now())
	if value != "fresh-fixture" || rotations != 1 || merges != 1 {
		t.Fatalf("DBSC refresh was lost or repeated: rotations=%d merges=%d", rotations, merges)
	}
	refresher.rotate = func(context.Context, aistudio.StorageState, aistudio.AuthExtension, string) ([]string, error) {
		return nil, chromeauth.ErrBoundSessionRejected
	}
	if err := lease.SaveStorageState(state); err != nil {
		t.Fatal(err)
	}
	if err := refresher.ensureBound(ctx); !aistudio.DefinitiveAuthenticationFailure(err) || merges != 1 {
		t.Fatalf("rejected DBSC session was not classified as authentication failure: %v", err)
	}
}

// TestAuthRefreshKeepsAccountSource verifies that missing renewal material never triggers local identity discovery.
func TestAuthRefreshKeepsAccountSource(t *testing.T) {
	directory := t.TempDir()
	storage := filepath.Join(directory, "storage-state.json")
	state := `{"cookies":[{"name":"SAPISID","value":"old","domain":".google.com","path":"/","secure":true,"sameSite":"Lax"}],"origins":[]}`
	if err := os.WriteFile(storage, []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := aistudio.LoadStorageState(storage)
	if err != nil {
		t.Fatal(err)
	}
	account := &aistudio.Account{
		ID: "user@example.com", Directory: directory, StoragePath: storage,
		RuntimePath: filepath.Join(directory, "runtime-state.json"), StorageState: loaded,
		Config: accountTestConfig("user@example.com"),
	}
	pool := aistudio.NewAccountPool([]*aistudio.Account{account}, 1)
	lease, err := pool.AcquireAccount(t.Context(), account.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	var cookies []aistudio.StateCookie
	for _, name := range []string{"SAPISID", "__Secure-1PAPISID", "__Secure-3PAPISID"} {
		cookies = append(cookies, aistudio.StateCookie{Name: name, Value: "chrome", Domain: ".google.com", Path: "/", Expires: -1, Secure: true, SameSite: "Lax"})
	}
	refresher := &authRuntimeRefresher{
		pool: pool, requests: newTestRequestRegistry(t),
		importCurrent: func(_ context.Context, source aistudio.AuthSource, _ aistudio.ChromeOAuthMaterial, _ string) (aistudio.StorageState, error) {
			updated := aistudio.StorageState{Cookies: cookies}
			updated.SetAuthExtension(aistudio.AuthExtension{
				Source: source, OAuth: &aistudio.ChromeOAuthMaterial{GaiaID: "gaia", RefreshToken: "token"},
			})
			return updated, nil
		},
		reset: func(string) error { return nil },
	}
	ctx := aistudio.ContextWithAccountLease(t.Context(), lease)
	if refresher.Available(ctx) {
		t.Fatal("没有 OAuth 续签材料的账户被判定为可续签")
	}
	if err := refresher.Refresh(ctx, lease.AuthGeneration()); err == nil {
		t.Fatal("没有 OAuth 续签材料的账户续签成功")
	}
	if stored, err := os.ReadFile(storage); err != nil || string(stored) != state {
		t.Fatalf("续签失败后认证状态被改写: %s err=%v", stored, err)
	}

	chrome := aistudio.StorageState{Cookies: cookies}
	chrome.SetAuthExtension(aistudio.AuthExtension{
		Source: aistudio.AuthSource{Browser: "chrome", Email: account.ID},
		OAuth:  &aistudio.ChromeOAuthMaterial{GaiaID: "gaia", RefreshToken: "token"},
	})
	if err := lease.SaveStorageState(chrome); err != nil {
		t.Fatal(err)
	}
	login := aistudio.StorageState{Cookies: cookies}
	login.SetAuthExtension(aistudio.AuthExtension{Source: aistudio.AuthSource{Browser: "camoufox", Email: account.ID}})
	if err := replaceAccountState(t.Context(), lease, login, ""); err != nil {
		t.Fatal(err)
	}
	stored, err := aistudio.LoadStorageState(storage)
	if err != nil {
		t.Fatal(err)
	}
	if extension, _, err := stored.AuthExtension(); err != nil || extension.OAuth == nil || extension.Source.Browser != "chrome" || extension.Bound != nil {
		t.Fatalf("重新登录后的认证扩展 %+v err=%v", extension, err)
	}
}

func TestKeepAuthExtensionWithNativeSource(t *testing.T) {
	for _, test := range []struct {
		name       string
		email      string
		freshOAuth bool
		oldOAuth   bool
		wantOld    bool
	}{
		{name: "native relogin", email: "user@example.test", oldOAuth: true, wantOld: true},
		{name: "case insensitive email", email: "USER@example.test", oldOAuth: true, wantOld: true},
		{name: "different account", email: "other@example.test", oldOAuth: true},
		{name: "fresh renewal material", email: "user@example.test", oldOAuth: true, freshOAuth: true},
		{name: "no previous renewal material", email: "user@example.test"},
	} {
		t.Run(test.name, func(t *testing.T) {
			previous := aistudio.AuthExtension{Source: aistudio.AuthSource{Browser: "chrome", Root: "fixture-root", Profile: "Default", Email: "user@example.test"}}
			if test.oldOAuth {
				previous.OAuth = &aistudio.ChromeOAuthMaterial{GaiaID: "fixture-gaia", RefreshToken: "old-fixture"}
				previous.Bound = &aistudio.BoundSession{ID: "old-session"}
			}
			current := aistudio.StorageState{}
			current.SetAuthExtension(previous)
			fresh := aistudio.AuthExtension{Source: aistudio.AuthSource{Browser: "camoufox", Email: test.email}}
			if test.freshOAuth {
				fresh.OAuth = &aistudio.ChromeOAuthMaterial{GaiaID: "fixture-gaia", RefreshToken: "fresh-fixture"}
				fresh.Bound = &aistudio.BoundSession{ID: "fresh-session"}
			}
			next := aistudio.StorageState{Cookies: []aistudio.StateCookie{{Name: "SAPISID", Value: "new-fixture", Domain: ".google.com"}}}
			next.SetAuthExtension(fresh)
			if err := keepAuthExtension(&next, current); err != nil {
				t.Fatal(err)
			}
			kept, exists, err := next.AuthExtension()
			want := fresh
			if test.wantOld {
				want = previous
				want.Bound = nil
			}
			if err != nil || !exists || kept.Source != want.Source || (kept.OAuth != nil) != (want.OAuth != nil) || kept.OAuth != nil && kept.OAuth.RefreshToken != want.OAuth.RefreshToken {
				t.Fatal("relogin did not preserve the correct account's renewal source and material")
			}
			if !reflect.DeepEqual(kept.Bound, want.Bound) {
				t.Fatal("relogin reused an old DBSC session or dropped a fresh session")
			}
			if next.Cookies[0].Value != "new-fixture" {
				t.Fatal("preserving renewal material replaced fresh cookies")
			}
		})
	}
}

func TestLoginAccountPreservesNativeRenewalMaterial(t *testing.T) {
	for _, test := range []struct {
		name, email, oldEmail string
		freshOAuth, canceled  bool
		failConfig            bool
		wantOld, wantError    bool
	}{
		{name: "native relogin", wantOld: true},
		{name: "case insensitive", email: "USER@example.test", wantOld: true},
		{name: "fresh OAuth", freshOAuth: true},
		{name: "different known old email", oldEmail: "other@example.test"},
		{name: "wrong login identity", email: "other@example.test", wantError: true},
		{name: "canceled login", canceled: true, wantError: true},
		{name: "config write failure", failConfig: true, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			admin := newAccountTestAdmin(t)
			state, err := aistudio.ParseCookieImport("SAPISID=old-fixture; __Secure-1PAPISID=one; __Secure-3PAPISID=three")
			if err != nil {
				t.Fatal(err)
			}
			oldEmail := test.oldEmail
			if oldEmail == "" {
				oldEmail = "user@example.test"
			}
			old := aistudio.AuthExtension{
				Source: aistudio.AuthSource{Browser: "chrome", Root: "fixture-root", Profile: "Default", Email: oldEmail},
				OAuth:  &aistudio.ChromeOAuthMaterial{GaiaID: "old-gaia", RefreshToken: "old-fixture"},
			}
			initial := old
			initial.Source.Email = "user@example.test"
			state.SetAuthExtension(initial)
			cfg := accountTestConfig("user@example.test")
			cfg.AuthUser = 2
			created, err := admin.addAccount(t.Context(), cfg, state, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if test.oldEmail != "" {
				lease, err := admin.pool.AcquireAccount(t.Context(), created.ID)
				if err != nil {
					t.Fatal(err)
				}
				state.SetAuthExtension(old)
				err = errors.Join(lease.SaveStorageState(state), lease.Release())
				if err != nil {
					t.Fatal(err)
				}
			}
			storedAccount, err := admin.pool.Account(created.ID)
			if err != nil {
				t.Fatal(err)
			}
			configPath := storedAccount.ConfigPath
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			email := test.email
			if email == "" {
				email = created.ID
			}
			fresh := aistudio.AuthExtension{Source: aistudio.AuthSource{Browser: "camoufox", Email: email}}
			if test.freshOAuth {
				fresh.OAuth = &aistudio.ChromeOAuthMaterial{GaiaID: "fresh-gaia", RefreshToken: "fresh-fixture"}
			}
			calls := 0
			admin.login = accountLoginFunc(func(_ context.Context, request aistudio.IsolatedLoginRequest) (aistudio.IsolatedLoginResult, error) {
				calls++
				if request.AuthUser != 0 {
					t.Fatal("isolated native relogin did not use its new single-account session")
				}
				if test.canceled {
					cancel()
				}
				if test.failConfig {
					storedAccount.ConfigPath = storedAccount.Directory
				}
				next, err := aistudio.ParseCookieImport("SAPISID=new-fixture; __Secure-1PAPISID=new-one; __Secure-3PAPISID=new-three")
				if err != nil {
					t.Fatal(err)
				}
				next.SetAuthExtension(fresh)
				return aistudio.IsolatedLoginResult{Email: email, StorageState: next}, nil
			})
			_, err = admin.LoginAccount(ctx, created.ID, nil)
			// Join background verification before reopening runtime-state.json on Windows.
			admin.cancelTransition(created.ID)
			storedAccount.ConfigPath = configPath
			if (err != nil) != test.wantError || calls != 1 || test.canceled && !errors.Is(err, context.Canceled) {
				t.Fatalf("relogin calls=%d error=%v", calls, err)
			}
			loaded, err := admin.store.Load()
			if err != nil || len(loaded) != 1 {
				t.Fatalf("reload accounts=%d err=%v failures=%v", len(loaded), err, admin.store.Failures())
			}
			want := fresh
			if test.wantOld || test.wantError {
				want = old
			}
			kept, exists, err := loaded[0].StorageState.AuthExtension()
			if err != nil || !exists || !reflect.DeepEqual(kept, want) {
				t.Fatal("LoginAccount did not preserve the correct renewal source and OAuth")
			}
			wantCookie, wantAuthUser := "new-fixture", 0
			if test.wantError {
				wantCookie, wantAuthUser = "old-fixture", 2
			}
			if loaded[0].StorageState.Cookies[0].Value != wantCookie || loaded[0].Config.AuthUser != wantAuthUser {
				t.Fatal("relogin saved partial cookies or an incorrect auth_user")
			}
			lease, err := admin.pool.AcquireAccount(t.Context(), created.ID)
			if err != nil {
				t.Fatalf("relogin did not release a usable account lease: %v", err)
			}
			_ = lease.Release()
		})
	}
}
