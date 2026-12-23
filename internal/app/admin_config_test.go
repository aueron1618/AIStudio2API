package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
	"github.com/Mag1cFall/AIStudio2API/internal/api"
	"github.com/Mag1cFall/AIStudio2API/internal/camoufoxnative"
	"github.com/Mag1cFall/AIStudio2API/internal/config"
)

type configTestService struct {
	*trackedService
	capacity [4]int
	bindings map[string][]string
}

func (service *configTestService) ApplyCapacity(warm, active, startup, perAccount int) {
	service.capacity = [4]int{warm, active, startup, perAccount}
}

func (service *configTestService) SetAPIKeyAccounts(bindings map[string][]string) {
	service.bindings = bindings
	service.trackedService.SetAPIKeyAccounts(bindings)
}

type configStartAdmin struct {
	*runtimeAdmin
}

type requestSettingsService struct {
	managedService
	request aistudio.GenerateRequest
}

func (service *requestSettingsService) Generate(_ context.Context, request aistudio.GenerateRequest) (<-chan aistudio.Event, error) {
	service.request = request
	return nil, nil
}

func (admin configStartAdmin) StartService(context.Context) (api.AdminStatus, error) {
	admin.service.state.Store(serviceRunning)
	return api.AdminStatus{State: "RUNNING", Running: true}, nil
}

func (admin configStartAdmin) StopService(context.Context) (api.AdminStatus, error) {
	admin.service.state.Store(serviceStopped)
	return api.AdminStatus{State: "STOPPED"}, nil
}

func newTestRequestRegistry(t *testing.T) *requestRegistry {
	t.Helper()
	registry := newRequestRegistry()
	t.Cleanup(registry.close)
	return registry
}

func configTestGeneration(t *testing.T, ctx context.Context, path string, cfg config.Config) *runtimeGeneration {
	t.Helper()
	pool := aistudio.NewAccountPool(nil, cfg.PerAccountConcurrency)
	requests := newTestRequestRegistry(t)
	service := &configTestService{trackedService: &trackedService{pool: pool, requests: requests}}
	service.SetAutoContinuation(cfg.AutoContinuation)
	mapping, _ := config.ParseModelMapping(cfg.ModelMapping)
	service.SetRequestPolicy(mapping, cfg.MaxAccountSwitches)
	admin := &runtimeAdmin{configPath: path, config: cfg, pool: pool, requests: requests, service: service.trackedService}
	admin.ApplyAccountSelection(cfg)
	return &runtimeGeneration{
		service: service, admin: configStartAdmin{admin}, config: cfg,
		lifecycleCancel: func() {}, closeRuntime: func() error { return nil },
	}
}

func TestInitialRuntimeReuseAndReplacement(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(map[bool]string{false: "reuse", true: "replace"}[changed], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".env")
			cfg := config.Default()
			if err := cfg.Save(path); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			initial := configTestGeneration(t, t.Context(), path, cfg)
			built, closed := 0, 0
			initial.closeRuntime = func() error { closed++; return nil }
			manager := &runtimeManager{
				lifecycle: t.Context(), configPath: path, current: initial, initial: initial,
				activeManagement: cfg, requests: initial.service.(*configTestService).requests,
				factory: func(_ context.Context, lifecycle context.Context, cfg config.Config, _ *requestRegistry) (*runtimeGeneration, error) {
					built++
					return configTestGeneration(t, lifecycle, path, cfg), nil
				},
			}
			manager.settings.Store(requestSettingsOf(cfg))
			if changed {
				cfg.AutoContinuation = !cfg.AutoContinuation
				if err := cfg.Save(path); err != nil {
					t.Fatal(err)
				}
			}
			status, err := manager.StartService(t.Context())
			if err != nil || !status.Running || manager.initial != nil {
				t.Fatalf("initial start: %+v, %v", status, err)
			}
			if changed && (built != 1 || closed != 1 || manager.current == initial) || !changed && (built != 0 || closed != 0 || manager.current != initial) {
				t.Fatalf("initial generation was incorrectly reused or rebuilt: built=%d closed=%d", built, closed)
			}
			if _, err := manager.StopService(t.Context()); err != nil {
				t.Fatal(err)
			}
			previousBuilds := built
			if _, err := manager.StartService(t.Context()); err != nil || built != previousBuilds+1 {
				t.Fatalf("subsequent start reused the initial exception: built=%d err=%v", built, err)
			}
			if err := manager.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestAdminConfig 验证凭据保存、密码保留、热加载键不触发重启与仅必要键触发重启标记
func TestAdminConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	cfg := config.Default()
	cfg.AdminAuthEnabled = true
	cfg.AdminUsername = "operator"
	cfg.AdminPassword = "test-password"
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	generation := configTestGeneration(t, ctx, path, cfg)
	service := generation.service.(*configTestService)
	manager := &runtimeManager{activeManagement: cfg, current: generation, requests: service.requests, logs: &logOutput{}}
	value, err := manager.RuntimeConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "test-password") || !value.AdminPasswordSet || !value.BuildNativeNonstream {
		t.Fatalf("config=%s", raw)
	}
	if value.AccountSwitchInterval != config.AccountSwitchIntervalOff || value.MaxQuotaSwitches != config.MaxQuotaSwitchesOff {
		t.Fatalf("default switch policy = interval:%q quota:%q", value.AccountSwitchInterval, value.MaxQuotaSwitches)
	}
	value.Proxy = "http://127.0.0.1:1234"
	value.AutoStart = true
	value.AccountSwitchInterval = "5"
	value.MaxQuotaSwitches = "1"
	if _, err := manager.UpdateRuntimeConfig(ctx, value); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(path)
	if err != nil || saved.AdminPassword != cfg.AdminPassword {
		t.Fatalf("password changed: %v", err)
	}
	if !saved.AutoStart || saved.AccountSwitchInterval != "5" || saved.MaxQuotaSwitches != "1" {
		t.Fatalf("saved fields mismatch: auto_start=%v interval=%q quota=%q", saved.AutoStart, saved.AccountSwitchInterval, saved.MaxQuotaSwitches)
	}
	service.state.Store(serviceRunning)
	manager.requests.start(aistudio.GenerateRequest{ID: "req-active", Model: "gemini-flash-latest"}, func() {})
	password := "new-test-password"
	value.AdminPassword = &password
	value.APIKey = "new-hot-api-key"
	value.BuildNativeNonstream = false
	value.YouTubeLinks = false
	value.StripThoughtSignatures = true
	value.ContinuationRewrite = false
	value.ContinuationPrompt = "custom prompt"
	value.RequestTimeout = "90s"
	value.InitTimeout = "45s"
	value.FirstEventTimeout = "30"
	value.FirstEventHedge = "10"
	value.FirstEventHedgeModels = "gemini-2.5-pro"
	value.UpstreamChannels = []string{"playground", "build"}
	value.DiscoverHiddenModels = true
	value.BuildChatModels = false
	value.HideModels = "models/gemini-hidden"
	value.GenerateContentAccounts = "offline@example.test"
	value.SillyTavernAPIKeys = value.APIKey
	value, err = manager.UpdateRuntimeConfig(ctx, value)
	if err != nil {
		t.Fatal(err)
	}
	if value.ManagementRestartRequired || value.ServiceRestartRequired || value.AdminPassword != nil || value.ActiveRequests != 1 {
		t.Fatalf("hot reload fields should not require restart and should report active_requests=1: %+v", value)
	}
	if value.BuildChatModels || value.HideModels != "models/gemini-hidden" || value.GenerateContentAccounts != "offline@example.test" || value.SillyTavernAPIKeys != value.ActiveAPIKey ||
		!errors.Is(manager.modelUnavailable("gemini-hidden"), aistudio.ErrModelNotFound) {
		t.Fatalf("new settings were not saved and published: %+v", value)
	}
	// 仅修改监听地址或预览监听地址才触发管理进程重启
	value.ListenAddr = "127.0.0.1:2999"
	decorated := manager.decorateRuntimeConfig(value, cfg)
	if !decorated.ManagementRestartRequired {
		t.Fatalf("listen_addr change should require management restart: %+v", decorated)
	}
	value.ListenAddr = cfg.ListenAddr
	value.PreviewListenAddr = "127.0.0.1:3050"
	decorated = manager.decorateRuntimeConfig(value, cfg)
	if !decorated.ManagementRestartRequired {
		t.Fatalf("preview_listen_addr change should require management restart: %+v", decorated)
	}
	value.PreviewListenAddr = cfg.PreviewListenAddr
	// 修改 WAA_BACKEND / AISTUDIO_AUTH_STATES 仅在生成服务运行时触发重启标记，已停止时不触发
	value.WAABackend = config.WAABackendCamoufox
	service.state.Store(serviceStopped)
	if got := manager.decorateRuntimeConfig(value, cfg); got.ServiceRestartRequired {
		t.Fatalf("stopped service should not require restart: %+v", got)
	}
	service.state.Store(serviceRunning)
	if got := manager.decorateRuntimeConfig(value, cfg); !got.ServiceRestartRequired {
		t.Fatalf("running service should require restart on WAA_BACKEND change: %+v", got)
	}
	value.WAABackend = cfg.WAABackend
	value.AuthStates = "auth-other"
	if got := manager.decorateRuntimeConfig(value, cfg); !got.ServiceRestartRequired {
		t.Fatalf("running service should require restart on AISTUDIO_AUTH_STATES change: %+v", got)
	}
	value.AuthStates = cfg.AuthStates
	// 非法换号间隔与额度换号上限返回 400
	badInterval := value
	badInterval.AccountSwitchInterval = "0"
	if _, err := manager.UpdateRuntimeConfig(ctx, badInterval); err == nil {
		t.Fatal("ACCOUNT_SWITCH_INTERVAL=0 should be rejected")
	}
	badQuota := value
	badQuota.MaxQuotaSwitches = "-1"
	if _, err := manager.UpdateRuntimeConfig(ctx, badQuota); err == nil {
		t.Fatal("MAX_QUOTA_SWITCHES=-1 should be rejected")
	}
	value.AdminPassword = new(string)
	_, err = manager.UpdateRuntimeConfig(ctx, value)
	var status interface{ HTTPStatus() int }
	if !errors.As(err, &status) || status.HTTPStatus() != http.StatusBadRequest {
		t.Fatalf("empty enabled password error = %v", err)
	}
	value.AdminAuthEnabled = false
	if _, err := manager.UpdateRuntimeConfig(ctx, value); err != nil {
		t.Fatal(err)
	}
}

func TestSillyTavernTransformationsUseAuthenticatedKey(t *testing.T) {
	service := &requestSettingsService{}
	manager := &runtimeManager{current: &runtimeGeneration{service: service}}
	cfg := config.Default()
	cfg.ProxyAPIKey, cfg.SillyTavernAPIKeys = "chat-key, other-key", "unknown, chat-key"
	cfg.UserMessageRewrite, cfg.ThinkingGuard = config.UserMessageRewriteTraditional, true
	manager.settings.Store(requestSettingsOf(cfg))
	request := aistudio.GenerateRequest{AntiTruncation: true}
	for _, key := range []string{"chat-key", "other-key", ""} {
		ctx := aistudio.ContextWithAPIKey(t.Context(), key)
		if _, err := manager.Generate(ctx, request); err != nil {
			t.Fatal(err)
		}
		want := key == "chat-key"
		if !service.request.AntiTruncation || service.request.ThinkingGuard != want || (service.request.UserMessageRewrite == cfg.UserMessageRewrite) != want {
			t.Fatalf("SillyTavern transformations for key %q: %+v", key, service.request)
		}
	}
	cfg.SillyTavernAPIKeys = ""
	manager.settings.Store(requestSettingsOf(cfg))
	if _, err := manager.Generate(t.Context(), request); err != nil || !service.request.ThinkingGuard || service.request.UserMessageRewrite != cfg.UserMessageRewrite {
		t.Fatalf("unset scope did not apply transformations to an unkeyed request: %+v, %v", service.request, err)
	}
}

func TestAutoContinuationConfigIsImmediateAndPreservesOmittedField(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	cfg := config.Default()
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	generation := configTestGeneration(t, t.Context(), path, cfg)
	service := generation.service.(*configTestService)
	manager := &runtimeManager{activeManagement: cfg, current: generation, logs: &logOutput{}}
	value, err := manager.RuntimeConfig(t.Context())
	if err != nil || value.AutoContinuation == nil || !*value.AutoContinuation {
		t.Fatalf("missing enabled default in management DTO: %+v, %v", value, err)
	}
	disabled := false
	value.AutoContinuation = &disabled
	updated, err := manager.UpdateRuntimeConfig(t.Context(), value)
	if err != nil || updated.AutoContinuation == nil || *updated.AutoContinuation || !service.autoContinuationDisabled.Load() {
		t.Fatalf("disable did not apply immediately: %+v, %v", updated, err)
	}
	if !sameDataConfig(updated, cfg, dataConfigOverrides{}) {
		t.Fatal("auto continuation incorrectly requires a service restart")
	}
	updated.AutoContinuation = nil
	if _, err := manager.UpdateRuntimeConfig(t.Context(), updated); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(path)
	if err != nil || loaded.AutoContinuation || !service.autoContinuationDisabled.Load() {
		t.Fatalf("omitted field re-enabled continuation: %+v, %v", loaded, err)
	}
	enabled := true
	updated.AutoContinuation = &enabled
	if _, err := manager.UpdateRuntimeConfig(t.Context(), updated); err != nil || service.autoContinuationDisabled.Load() {
		t.Fatalf("re-enabling failed: %v", err)
	}
}

func TestLocalRuntimeConfigEnvironmentLocksAndDTO(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	cfg := config.Default()
	cfg.AntiTruncation, cfg.AutoContinuation = true, false
	cfg.ProxyAPIKey, cfg.APIKeyAccounts = "test-key", "test-key:file@example.com"
	cfg.AccountOrder, cfg.ModelAccounts = "file@example.com", "test-model:file@example.com"
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTI_TRUNCATION", "false")
	t.Setenv("AUTO_CONTINUATION", "true")
	t.Setenv("API_KEY_ACCOUNTS", "test-key:env@example.com")
	t.Setenv("ACCOUNT_ORDER", "env@example.com")
	t.Setenv("MODEL_ACCOUNTS", "test-model:env@example.com")
	t.Setenv("FIRST_EVENT_HEDGE_MODELS", "locked-model")
	t.Setenv("WARM_WORKER_LIMIT", "0")
	saved, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	manager := &runtimeManager{
		activeManagement: saved, current: configTestGeneration(t, t.Context(), path, saved), logs: &logOutput{},
	}
	manager.settings.Store(requestSettingsOf(saved))
	value, err := manager.RuntimeConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"anti_truncation", "auto_continuation", "first_event_hedge_models", "api_key_accounts", "account_order", "model_accounts", "environment", "invalid"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("management DTO is missing %s", key)
		}
	}
	value.AntiTruncation, value.AutoContinuation = true, new(bool)
	value.APIKeyAccounts, value.FirstEventHedgeModels = "test-key:changed@example.com", "changed-model"
	value.AccountOrder, value.ModelAccounts = "changed@example.com", "test-model:changed@example.com"
	value.WarmWorkerLimit = 1
	updated, err := manager.UpdateRuntimeConfig(t.Context(), value)
	if err != nil || updated.AntiTruncation || updated.AutoContinuation == nil || !*updated.AutoContinuation ||
		updated.APIKeyAccounts != saved.APIKeyAccounts || updated.FirstEventHedgeModels != saved.FirstEventHedgeModels || updated.WarmWorkerLimit != 0 {
		t.Fatalf("environment overrides were changed: %+v, %v", updated, err)
	}
	service := manager.current.service.(*configTestService)
	if service.autoContinuationDisabled.Load() || manager.antiTruncationEnabled() || !slices.Equal(service.bindings["test-key"], []string{"env@example.com"}) {
		t.Fatal("locked runtime values were changed")
	}
	if updated.AccountOrder != saved.AccountOrder || updated.ModelAccounts != saved.ModelAccounts ||
		manager.current.config.AccountOrder != saved.AccountOrder || manager.current.config.ModelAccounts != saved.ModelAccounts {
		t.Fatal("locked account order or model bindings were changed")
	}
	if updated.ServiceRestartRequired || updated.ManagementRestartRequired {
		t.Fatalf("locked values incorrectly require a restart: %+v", updated)
	}
}

func TestContinuationAndHedgeControlsDoNotRequireRestart(t *testing.T) {
	cfg := config.Default()
	value := runtimeConfigDTO(cfg)
	value.AutoContinuation, value.AntiTruncation = new(bool), true
	value.ContinuationRewrite = !cfg.ContinuationRewrite
	value.FirstEventHedgeModels = "different-model"
	if !sameDataConfig(value, cfg, dataConfigOverrides{}) {
		t.Fatal("live continuation or hedge controls required a restart")
	}
}

func TestRequestPolicySaveAppliesWithoutRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	cfg := config.Default()
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	generation := configTestGeneration(t, t.Context(), path, cfg)
	manager := &runtimeManager{activeManagement: cfg, current: generation, logs: &logOutput{}}
	previous := requestSettingsOf(cfg)
	manager.settings.Store(previous)
	value := runtimeConfigDTO(cfg)
	value.ModelMapping, value.MaxAccountSwitches = "friendly:shared", 2
	value.NonstreamKeepalive, value.FakeStream = !cfg.NonstreamKeepalive, !cfg.FakeStream
	value.SearchModelAliases, value.GoogleSearch = !cfg.SearchModelAliases, !cfg.GoogleSearch
	value.ThinkingGuard, value.UserMessageRewrite = true, "traditional"
	updated, err := manager.UpdateRuntimeConfig(t.Context(), value)
	if err != nil || updated.ServiceRestartRequired || updated.ManagementRestartRequired || manager.current != generation {
		t.Fatalf("request policy required a restart: %+v, %v", updated, err)
	}
	service := generation.service.(*configTestService)
	if service.mappedModel("friendly") != "shared" || service.maxAccountSwitches.Load() != 2 {
		t.Fatal("saved request policy did not reach the active service")
	}
	settings := manager.settings.Load()
	if settings == previous || !reflect.DeepEqual(previous, requestSettingsOf(cfg)) || !reflect.DeepEqual(settings, requestSettingsOf(generation.config)) {
		t.Fatal("saving request settings mutated the old snapshot or failed to publish the new one")
	}
	if settings.modes.NonstreamKeepalive != value.NonstreamKeepalive || settings.modes.FakeStream != value.FakeStream ||
		settings.searchModelAliases != value.SearchModelAliases || settings.googleSearch != value.GoogleSearch ||
		!settings.thinkingGuard || settings.userMessageRewrite != "traditional" {
		t.Fatal("new requests did not receive the saved response, search, guard and rewrite settings")
	}
}

func TestRuntimeHotProxyAndTimeoutRespectLaunchOverride(t *testing.T) {
	const initial = "http://127.0.0.1:9100"
	const edited = "http://127.0.0.1:9101"
	for name, override := range map[string]string{"saved": "", "cli": "http://127.0.0.1:9102"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, ".env")
			cfg := config.Default()
			cfg.AutoStart, cfg.Proxy, cfg.AuthStates = false, initial, filepath.Join(dir, "accounts")
			if err := cfg.Save(path); err != nil {
				t.Fatal(err)
			}
			overrides := dataConfigOverrides{}
			want := edited
			if override != "" {
				overrides.proxy = &override
				overrides.Apply(&cfg)
				want = override
			}
			manager, err := newRuntimeManager(t.Context(), path, cfg, overrides)
			if err != nil {
				t.Fatal(err)
			}
			manager.logs = &logOutput{}
			t.Cleanup(func() {
				if err := manager.Close(); err != nil {
					t.Error(err)
				}
				manager.requests.close()
			})
			value, err := manager.RuntimeConfig(t.Context())
			if err != nil || value.Proxy != initial {
				t.Fatalf("saved proxy=%q, err=%v", value.Proxy, err)
			}
			value.Proxy, value.InitTimeout, value.RequestTimeout = edited, "45s", "90s"
			value, err = manager.UpdateRuntimeConfig(t.Context(), value)
			if err != nil || value.Proxy != edited || value.ActiveProxy != want || len(value.ProxyPool) != 1 || value.ProxyPool[0].Proxy != want || manager.egressProxy() != want {
				t.Fatalf("saved/active proxy mismatch: saved=%q active=%q pool=%v err=%v", value.Proxy, value.ActiveProxy, value.ProxyPool, err)
			}
			service := manager.current.service.(*trackedService)
			if service.workers.currentInitTimeout() != 45*time.Second || service.requestTimeout() != 90*time.Second {
				t.Fatal("saved deadlines did not reach the active worker and request managers")
			}
		})
	}
}

func TestAccountTimezoneNormalization(t *testing.T) {
	for _, test := range []struct {
		input, want string
		invalid     bool
	}{
		{"", "", false},
		{" \ufeff\u200b ", "", false},
		{" \ufeffAsia/\u200bShanghai\u2066 ", "Asia/Shanghai", false},
		{"Etc/UTC", "Etc/UTC", false},
		{"Mars/Olympus", "", true},
	} {
		t.Run(test.input, func(t *testing.T) {
			got, err := accountTimezone(test.input)
			if got != test.want || (err != nil) != test.invalid {
				t.Fatalf("accountTimezone(%q) = %q, %v", test.input, got, err)
			}
		})
	}
}

func TestStripThoughtSignaturesAppliesOnSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	cfg := config.Default()
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	manager := &runtimeManager{
		activeManagement: cfg, current: configTestGeneration(t, t.Context(), path, cfg), logs: &logOutput{},
	}
	manager.settings.Store(requestSettingsOf(cfg))
	value, err := manager.RuntimeConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(value)
	if err != nil || !strings.Contains(string(raw), `"strip_thought_signatures":false`) || strings.Contains(string(raw), "temporary_chat") {
		t.Fatal("management DTO omitted the new field or retained TemporaryChat")
	}
	value.StripThoughtSignatures = true
	updated, err := manager.UpdateRuntimeConfig(t.Context(), value)
	if err != nil || !updated.StripThoughtSignatures || updated.ServiceRestartRequired || !manager.current.config.StripThoughtSignatures {
		t.Fatal("signature setting was not applied immediately")
	}
	saved, err := config.Load(path)
	if err != nil || !saved.StripThoughtSignatures {
		t.Fatal("signature setting was not persisted")
	}
	t.Setenv("STRIP_THOUGHT_SIGNATURES", "false")
	updated, err = manager.UpdateRuntimeConfig(t.Context(), updated)
	if err != nil || updated.StripThoughtSignatures || !slices.Contains(updated.Environment, "STRIP_THOUGHT_SIGNATURES") {
		t.Fatal("signature setting ignored its environment lock")
	}
}

// TestCamoufoxAdvancedAdminConfigAndOptions 核对 Camoufox 高级设置的管理端保存、重启标记、无图形环境回退与 Worker 选项传递
func TestCamoufoxAdvancedAdminConfigAndOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	cfg := config.Default()
	cfg.WAABackend = config.WAABackendCamoufox
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	origHasDisplay := camoufoxHasDisplay
	t.Cleanup(func() { camoufoxHasDisplay = origHasDisplay })
	camoufoxHasDisplay = func() bool { return false }

	ctx := t.Context()
	generation := configTestGeneration(t, ctx, path, cfg)
	service := generation.service.(*configTestService)
	service.state.Store(serviceRunning)
	manager := &runtimeManager{activeManagement: cfg, current: generation, requests: service.requests, logs: &logOutput{}}

	value, err := manager.RuntimeConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if value.CamoufoxHeaded || value.CamoufoxBrowserMode != config.CamoufoxBrowserModeIsolated || value.CamoufoxDisplayAvailable {
		t.Fatalf("initial value = %+v", value)
	}

	// 非法浏览器实例方式返回 400
	bad := value
	bad.CamoufoxBrowserMode = "invalid"
	if _, err := manager.UpdateRuntimeConfig(ctx, bad); err == nil {
		t.Fatal("invalid CAMOUFOX_BROWSER_MODE should fail")
	}

	// 保存非默认值并核对生成服务重启标记
	value.CamoufoxHeaded = true
	value.CamoufoxBrowserMode = config.CamoufoxBrowserModeShared
	updated, err := manager.UpdateRuntimeConfig(ctx, value)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.CamoufoxHeaded || updated.CamoufoxBrowserMode != config.CamoufoxBrowserModeShared {
		t.Fatalf("updated = %+v", updated)
	}

	if active := manager.currentConfig(); updated.ServiceRestartRequired || !active.CamoufoxHeaded || active.CamoufoxBrowserMode != config.CamoufoxBrowserModeShared {
		t.Fatal("camoufox options did not apply without a generation restart")
	}
	legacy := updated
	legacy.CamoufoxHeaded, legacy.CamoufoxBrowserMode = false, ""
	if saved, err := manager.UpdateRuntimeConfig(ctx, legacy); err != nil || !saved.CamoufoxHeaded || saved.CamoufoxBrowserMode != config.CamoufoxBrowserModeShared {
		t.Fatalf("saving without Camoufox fields lost saved options (error: %v)", err)
	}
	if got := manager.decorateRuntimeConfig(updated, cfg); got.ServiceRestartRequired {
		t.Fatalf("camoufox running service should apply camoufox advanced change on next request without restart: %+v", got)
	}
	// SpiderMonkey 后端运行时同样不因 Camoufox 高级设置要求重启
	smCfg := config.Default()
	smUpdated := updated
	smUpdated.WAABackend = config.WAABackendSpiderMonkey
	if got := manager.decorateRuntimeConfig(smUpdated, smCfg); got.ServiceRestartRequired {
		t.Fatalf("spidermonkey running service should not require restart: %+v", got)
	}

	// 核对 CAMOUFOX_PATH / CAMOUFOX_VERSION 校验（缺失路径与非法版本拒绝，自定义值在 Camoufox 运行中触发重启标记）
	missingPath := value
	missingPath.CamoufoxPath = filepath.Join(t.TempDir(), "missing-camoufox")
	if _, err := manager.UpdateRuntimeConfig(ctx, missingPath); err == nil {
		t.Fatal("missing CAMOUFOX_PATH should fail")
	}
	badVer := value
	badVer.CamoufoxVersion = "../bad"
	if _, err := manager.UpdateRuntimeConfig(ctx, badVer); err == nil {
		t.Fatal("invalid CAMOUFOX_VERSION should fail")
	}
	withVer := value
	withVer.CamoufoxVersion = "158.0.1-clock.2"
	savedWithVer, err := manager.UpdateRuntimeConfig(ctx, withVer)
	if err != nil {
		t.Fatalf("different major CAMOUFOX_VERSION should be allowed: %v", err)
	}
	if got := manager.decorateRuntimeConfig(savedWithVer, cfg); !got.ServiceRestartRequired {
		t.Fatalf("changing camoufox_version while camoufox backend running should require restart: %+v", got)
	}
	smUpdated.CamoufoxVersion = "158.0.1-clock.2"
	if got := manager.decorateRuntimeConfig(smUpdated, smCfg); got.ServiceRestartRequired {
		t.Fatalf("spidermonkey running service should not require restart on camoufox_version change: %+v", got)
	}

	// 核对 effectiveCamoufoxOptions 全部组合（有头与共用可自由组合，无显示环境回退无头）
	headed, shared, fallback := effectiveCamoufoxOptions(config.Config{
		WAABackend:          config.WAABackendCamoufox,
		CamoufoxHeaded:      true,
		CamoufoxBrowserMode: config.CamoufoxBrowserModeShared,
	}, true)
	if !headed || !shared || fallback {
		t.Fatalf("headed shared with display = (%v, %v, %v), want (true, true, false)", headed, shared, fallback)
	}
	headed, shared, fallback = effectiveCamoufoxOptions(config.Config{
		WAABackend:          config.WAABackendCamoufox,
		CamoufoxHeaded:      true,
		CamoufoxBrowserMode: config.CamoufoxBrowserModeIsolated,
	}, true)
	if !headed || shared || fallback {
		t.Fatalf("headed isolated with display = (%v, %v, %v), want (true, false, false)", headed, shared, fallback)
	}
	headed, shared, fallback = effectiveCamoufoxOptions(config.Config{
		WAABackend:          config.WAABackendCamoufox,
		CamoufoxHeaded:      true,
		CamoufoxBrowserMode: config.CamoufoxBrowserModeShared,
	}, false)
	if headed || !shared || !fallback {
		t.Fatalf("headed shared without display = (%v, %v, %v), want (false, true, true)", headed, shared, fallback)
	}
	headed, shared, fallback = effectiveCamoufoxOptions(config.Config{
		WAABackend:          config.WAABackendCamoufox,
		CamoufoxHeaded:      false,
		CamoufoxBrowserMode: config.CamoufoxBrowserModeShared,
	}, true)
	if headed || !shared || fallback {
		t.Fatalf("headless shared = (%v, %v, %v), want (false, true, false)", headed, shared, fallback)
	}
	headed, shared, fallback = effectiveCamoufoxOptions(config.Config{
		WAABackend:          config.WAABackendCamoufox,
		CamoufoxHeaded:      false,
		CamoufoxBrowserMode: config.CamoufoxBrowserModeIsolated,
	}, true)
	if headed || shared || fallback {
		t.Fatalf("headless isolated = (%v, %v, %v), want (false, false, false)", headed, shared, fallback)
	}
	for _, hasDisplay := range []bool{true, false} {
		headed, shared, fallback = effectiveCamoufoxOptions(config.Config{
			WAABackend:          config.WAABackendSpiderMonkey,
			CamoufoxHeaded:      true,
			CamoufoxBrowserMode: config.CamoufoxBrowserModeShared,
		}, hasDisplay)
		if headed || shared || fallback {
			t.Fatalf("spidermonkey with headed (hasDisplay=%v) = (%v, %v, %v), want (false, false, false)", hasDisplay, headed, shared, fallback)
		}
	}

	// 核对 SetCamoufoxOptions 与 workerConfigFor 传递 Headless 与 SharedBrowser，以及热切换不匹配判定
	acct := &aistudio.Account{ID: "a@example.com", StoragePath: filepath.Join(t.TempDir(), "state.json")}
	wmHeaded := &accountWorkerManager{camoufox: camoufoxWorkerPath, accounts: map[string]*accountWorker{
		acct.ID: {id: acct.ID, config: camoufoxnative.Options{ExecutablePath: camoufoxWorkerPath, Headless: true, SharedBrowser: false}},
	}}
	if !wmHeaded.SetCamoufoxOptions(true, true) {
		t.Fatal("SetCamoufoxOptions(true, true) should report changed")
	}
	if wmHeaded.SetCamoufoxOptions(true, true) {
		t.Fatal("duplicate SetCamoufoxOptions(true, true) should report unchanged")
	}
	if wmHeaded.accounts[acct.ID].config.Headless || !wmHeaded.accounts[acct.ID].config.SharedBrowser {
		t.Fatalf("existing account config after SetCamoufoxOptions(true, true) = %+v, want Headless=false SharedBrowser=true", wmHeaded.accounts[acct.ID].config)
	}
	if opts := wmHeaded.workerConfigFor(acct, aistudio.AccountConfig{}); opts.Headless || !opts.SharedBrowser {
		t.Fatalf("headed shared worker opts = %+v, want Headless=false SharedBrowser=true", opts)
	}
	// 模拟已运行无头独立 Worker，切到有头共用后应被识别为不匹配（已有租约继续沿用原 Worker，由独占空闲路径关闭）
	wmHeaded.accounts[acct.ID].worker = &stubManagedWorker{NativeWorker: &aistudio.NativeWorker{}}
	wmHeaded.accounts[acct.ID].workerHeadless = true
	wmHeaded.accounts[acct.ID].workerSharedBrowser = false
	if !wmHeaded.accounts[acct.ID].camoufoxModeMismatchLocked() {
		t.Fatal("running headless isolated worker should mismatch headed shared target")
	}
	wmHeadless := &accountWorkerManager{camoufox: camoufoxWorkerPath, accounts: map[string]*accountWorker{
		acct.ID: {id: acct.ID, config: camoufoxnative.Options{ExecutablePath: camoufoxWorkerPath, Headless: false, SharedBrowser: false}},
	}}
	wmHeadless.SetCamoufoxOptions(false, true)
	if !wmHeadless.accounts[acct.ID].config.Headless || !wmHeadless.accounts[acct.ID].config.SharedBrowser {
		t.Fatalf("existing account config after SetCamoufoxOptions(false, true) = %+v, want Headless=true SharedBrowser=true", wmHeadless.accounts[acct.ID].config)
	}
	if opts := wmHeadless.workerConfigFor(acct, aistudio.AccountConfig{}); !opts.Headless || !opts.SharedBrowser {
		t.Fatalf("headless shared worker opts = %+v, want Headless=true SharedBrowser=true", opts)
	}
}

// stubManagedWorker 是用于生命周期单测的带桩关闭计数 Worker，状态始终为就绪
type stubManagedWorker struct {
	*aistudio.NativeWorker
	closeCalls atomic.Int32
}

func (worker *stubManagedWorker) Retire() {}

func (worker *stubManagedWorker) State() aistudio.WorkerState {
	return aistudio.WorkerState{Phase: aistudio.WorkerReady}
}

func (worker *stubManagedWorker) Close() error {
	worker.closeCalls.Add(1)
	return nil
}

// TestCamoufoxHotConfigDoesNotInterruptInFlightLease 验证同账户存在两条在途普通租约时保存有头/共用设置，
// 第二条已持租约请求不会提前关闭第一条在途流所用的旧 Worker；新到达的第三条租约等待全部在途租约释放并关闭旧 Worker 后才继续
func TestCamoufoxHotConfigDoesNotInterruptInFlightLease(t *testing.T) {
	dir := t.TempDir()
	acctDir := filepath.Join(dir, "a@example.com")
	if err := os.MkdirAll(acctDir, 0o700); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(acctDir, "storage-state.json")
	if err := os.WriteFile(statePath, []byte(`{"cookies":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	acct := &aistudio.Account{
		ID:          "a@example.com",
		Directory:   acctDir,
		StoragePath: statePath,
		RuntimePath: filepath.Join(acctDir, "runtime-state.json"),
		State:       aistudio.AccountReady,
		Config:      aistudio.AccountConfig{Label: "a@example.com", Enabled: true},
	}
	pool := aistudio.NewAccountPool([]*aistudio.Account{acct}, 2)
	manager := newAccountWorkerManager(pool, []*aistudio.Account{acct}, newRequestRegistry(), camoufoxWorkerPath, "", 5*time.Second, 1, 1, 1)
	defer func() { _ = manager.Close() }()

	aw := manager.accounts[acct.ID]
	oldWorker := &stubManagedWorker{NativeWorker: &aistudio.NativeWorker{}}
	aw.mu.Lock()
	aw.worker = oldWorker
	aw.workerHeadless = true
	aw.workerSharedBrowser = false
	aw.warm.Store(true)
	aw.mu.Unlock()

	// 请求 A 正在流式输出，请求 B 已拿到同账户第二条普通租约（PER_ACCOUNT_CONCURRENCY=2）
	leaseA, ok, err := pool.TryAcquireFor(context.Background(), aistudio.AccountSelection{AccountID: acct.ID})
	if err != nil || !ok {
		t.Fatalf("acquire leaseA: ok=%v err=%v", ok, err)
	}
	defer func() {
		if leaseA != nil {
			_ = leaseA.Release()
		}
	}()
	leaseB, ok, err := pool.TryAcquireFor(context.Background(), aistudio.AccountSelection{AccountID: acct.ID})
	if err != nil || !ok {
		t.Fatalf("acquire leaseB: ok=%v err=%v", ok, err)
	}
	defer func() {
		if leaseB != nil {
			_ = leaseB.Release()
		}
	}()

	// 保存设置：无头独立 -> 有头共用
	if !manager.SetCamoufoxOptions(true, true) {
		t.Fatal("SetCamoufoxOptions(true, true) should report changed")
	}

	// 请求 B 在持有普通租约期间进入准备路径，拿回请求 A 正在使用的旧 Worker 且不关闭它
	preparer, err := manager.startReservedWorker(aistudio.ContextWithAccountLease(context.Background(), leaseB), acct.ID)
	if err != nil || preparer == nil || preparer.worker != oldWorker {
		t.Fatalf("请求 B 准备 Worker：err=%v preparer=%+v，期望拿回旧 Worker", err, preparer)
	}

	aw.mu.Lock()
	stillOld := aw.worker == oldWorker
	aw.mu.Unlock()
	if !stillOld || oldWorker.closeCalls.Load() != 0 {
		t.Fatalf("请求 B 持普通租约准备期间提前关闭了请求 A 正在使用的旧 Worker: stillOld=%v closeCalls=%d", stillOld, oldWorker.closeCalls.Load())
	}
	if gen := aw.generation.Load(); gen != 0 {
		t.Fatalf("请求 A 结束前旧 Worker 世代发生变更: %d", gen)
	}

	// 新到达的请求 C 必须等待全部在途租约释放且旧 Worker 切换关闭后才拿到租约
	leaseCCh := make(chan *aistudio.AccountLease, 1)
	leaseCErrCh := make(chan error, 1)
	ctxC, cancelC := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelC()
	go func() {
		l, e := pool.AcquireFor(ctxC, aistudio.AccountSelection{AccountID: acct.ID})
		if e != nil {
			leaseCErrCh <- e
			return
		}
		leaseCCh <- l
	}()

	// 释放 B 后请求 A 仍在途，旧 Worker 仍不得关闭，且请求 C 不得抢先拿到租约
	_ = leaseB.Release()
	leaseB = nil
	select {
	case l := <-leaseCCh:
		_ = l.Release()
		t.Fatal("请求 A 仍在途时请求 C 提前拿到了租约，绕过了切换等待")
	case err := <-leaseCErrCh:
		t.Fatalf("请求 C 意外失败: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	aw.mu.Lock()
	stillOldAfterB := aw.worker == oldWorker
	aw.mu.Unlock()
	if !stillOldAfterB || oldWorker.closeCalls.Load() != 0 {
		t.Fatalf("仅释放请求 B、请求 A 仍在途时旧 Worker 已被提前关闭: stillOld=%v closeCalls=%d", stillOldAfterB, oldWorker.closeCalls.Load())
	}

	// 释放最后一条在途租约 A 后，独占切换路径应关闭旧 Worker，随后请求 C 立即拿到租约并见到新配置
	_ = leaseA.Release()
	leaseA = nil

	var leaseC *aistudio.AccountLease
	select {
	case leaseC = <-leaseCCh:
	case err := <-leaseCErrCh:
		t.Fatalf("请求 C 等待切换后获取租约失败: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("释放全部在途租约后，请求 C 超时未解除阻塞")
	}
	defer func() { _ = leaseC.Release() }()

	aw.mu.Lock()
	workerAfterSwitch := aw.worker
	cfgAfterSwitch := aw.config
	aw.mu.Unlock()
	if workerAfterSwitch != nil || oldWorker.closeCalls.Load() != 1 {
		t.Fatalf("全部在途租约结束后旧 Worker 未被独占路径关闭: worker=%v closeCalls=%d", workerAfterSwitch, oldWorker.closeCalls.Load())
	}
	if gen := aw.generation.Load(); gen != 1 {
		t.Fatalf("独占路径关闭旧 Worker 后世代应递增为 1，实际 %d", gen)
	}
	if cfgAfterSwitch.Headless || !cfgAfterSwitch.SharedBrowser {
		t.Fatalf("切换后目标配置错误: %+v, want Headless=false SharedBrowser=true", cfgAfterSwitch)
	}
}

type noopRunningService struct {
	managedService
}

func (s *noopRunningService) State() string { return "RUNNING" }

func (s *noopRunningService) ApplyCapacity(int, int, int, int)          {}
func (s *noopRunningService) SetAPIKeyAccounts(map[string][]string)     {}
func (s *noopRunningService) SetRequestPolicy([]config.ModelAlias, int) {}
func (s *noopRunningService) ApplyHotConfig(config.Config)              {}
func (s *noopRunningService) ApplyChannelsAndHidden(config.Config)      {}

// TestUpdateRuntimeConfigDoesNotClearRunningCamoufoxSource 验证运行 Camoufox 后端时同时把后端改为 SpiderMonkey 并修改来源，不清空运行中的准备状态
func TestUpdateRuntimeConfigDoesNotClearRunningCamoufoxSource(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".env")
	exeName := "camoufox.exe"
	cfDir := filepath.Join(dir, "cf-active")
	if err := os.MkdirAll(cfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfExe := filepath.Join(cfDir, exeName)
	if err := os.WriteFile(cfExe, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfDir, "application.ini"), []byte("[App]\nVersion=159.0-beta.44-stealth.2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { camoufoxnative.ConfigureSource("", "") })
	camoufoxnative.ConfigureSource(cfExe, "")
	if got, err := camoufoxnative.Prepare(context.Background(), ""); err != nil || got != cfExe {
		t.Fatalf("initial Prepare = %q, %v", got, err)
	}

	cfg := config.Default()
	cfg.WAABackend = config.WAABackendCamoufox
	cfg.CamoufoxPath = cfExe
	if err := cfg.Save(cfgPath); err != nil {
		t.Fatal(err)
	}
	pool := aistudio.NewAccountPool(nil, 1)
	requests := newRequestRegistry()
	admin := &runtimeAdmin{configPath: cfgPath, requests: requests, pool: pool, service: &trackedService{pool: pool}}
	stateSvc := &noopRunningService{}
	manager := &runtimeManager{
		configPath:       cfgPath,
		activeManagement: cfg,
		requests:         requests,
		logs:             &logOutput{dir: t.TempDir()},
		current:          &runtimeGeneration{service: stateSvc, admin: admin, config: cfg},
	}

	value, err := admin.RuntimeConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	value.WAABackend = config.WAABackendSpiderMonkey
	value.CamoufoxPath = ""
	value.CamoufoxVersion = "159.0-beta.44-stealth.1"
	if _, err := manager.UpdateRuntimeConfig(context.Background(), value); err != nil {
		t.Fatal(err)
	}
	ready, err := camoufoxnative.ReadyPath()
	if err != nil || ready != cfExe {
		t.Fatalf("saving spidermonkey+new source cleared running Camoufox ready state: ready=%q err=%v", ready, err)
	}
}
