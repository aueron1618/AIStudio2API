package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
)

func TestAuthMiddlewarePriorityAndMatching(t *testing.T) {
	requiredKey := "secret-123"
	handler := authMiddleware(func() (string, map[string][]string) { return requiredKey, nil }, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		name       string
		url        string
		headers    map[string]string
		wantStatus int
	}{
		{
			name:       "query key matches",
			url:        "/v1beta/models/gemini?key=secret-123",
			headers:    nil,
			wantStatus: http.StatusOK,
		},
		{
			name:       "x-goog-api-key matches while query has bogus token (SillyTavern + New API)",
			url:        "/v1beta/models/gemini?key=sk-user-bogus-token&alt=sse",
			headers:    map[string]string{"X-Goog-API-Key": "secret-123"},
			wantStatus: http.StatusOK,
		},
		{
			name:       "bearer token matches while query has bogus token",
			url:        "/v1beta/models/gemini?key=sk-user-bogus-token",
			headers:    map[string]string{"Authorization": "Bearer secret-123"},
			wantStatus: http.StatusOK,
		},
		{
			name:       "x-api-key matches",
			url:        "/v1/messages",
			headers:    map[string]string{"X-API-Key": "secret-123"},
			wantStatus: http.StatusOK,
		},
		{
			name:       "all mismatched",
			url:        "/v1beta/models/gemini?key=wrong-key",
			headers:    map[string]string{"X-Goog-API-Key": "wrong-header"},
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.url, nil)
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

func TestDynamicAPIKeysPreserveAdmittedScope(t *testing.T) {
	const primary, other = "primary-key-abcd", "competing-key-wxyz"
	keys := primary + ", " + other
	scope := []string{"a"}
	bindings := map[string][]string{primary: scope, other: {"b"}}
	reads := 0
	var admitted context.Context
	admin := &modelLogAdmin{}
	handler := requestLoggingMiddleware(admin, authMiddleware(func() (string, map[string][]string) {
		reads++
		return keys, bindings
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		admitted = r.Context()
		StartAccessLog(admitted)
		w.WriteHeader(http.StatusNoContent)
	})))
	request := httptest.NewRequest(http.MethodPost, "/v1/messages/count_tokens?key="+other, nil)
	request.Header.Set("X-Goog-API-Key", primary)
	request.Header.Set("Authorization", "Bearer "+other)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent || reads != 1 || admitted == nil {
		t.Fatal("request did not use one authentication snapshot")
	}
	const wantLabel = "\u2022\u2022\u2022\u2022abcd"
	if !admin.entry.Authorized || admin.entry.APIKey != wantLabel || admin.started.APIKey != wantLabel || admin.entry.Path != "/v1/messages/count_tokens" {
		t.Fatalf("access logs did not use the admitted masked key: start=%+v finish=%+v", admin.started, admin.entry)
	}
	sealed := anthropicSearchCipher(keys).Seal(nil, nil, []byte("search history"), nil)
	keys, bindings = "new-key", map[string][]string{"new-key": {"b"}}
	if plain, err := anthropicRequestCipher(admitted).Open(nil, nil, sealed, nil); err != nil || string(plain) != "search history" {
		t.Fatalf("admitted request did not retain its Anthropic cipher: %q, %v", plain, err)
	}
	scope[0] = "b"
	pool := aistudio.NewAccountPool([]*aistudio.Account{
		{ID: "a", Config: aistudio.AccountConfig{Enabled: true}, State: aistudio.AccountReady},
		{ID: "b", Config: aistudio.AccountConfig{Enabled: true}, State: aistudio.AccountReady},
	}, 1)
	pool.SetAPIKeyAccounts(bindings)
	groups, err := pool.ClassifyCandidates(admitted, aistudio.AccountSelection{}, []string{"a", "b"})
	if err != nil || !slices.Equal(groups.WarmReady, []string{"a"}) {
		t.Fatalf("key rotation widened an admitted request's scope: %+v, %v", groups, err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized || admin.entry.Authorized || admin.entry.APIKey != "" {
		t.Fatal("removed key authenticated another request")
	}
	request.Header.Set("Authorization", "Bearer new-key")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatal("new key required recreating the handler")
	}
	if _, err := anthropicRequestCipher(admitted).Open(nil, nil, sealed, nil); err == nil {
		t.Fatal("new admissions still use the old Anthropic cipher")
	}
}

func TestDynamicAPIKeysWithRequestedAccountAndChannel(t *testing.T) {
	for _, route := range []struct {
		prefix  string
		channel aistudio.Channel
		action  string
	}{
		{"/v1", aistudio.ChannelPlayground, ""},
		{"/build/v1", aistudio.ChannelBuild, ""},
		{"/v1", aistudio.ChannelPlayground, "/models/test:generateContent"},
		{"/build/v1", aistudio.ChannelBuild, "/models/test:generateContent"},
		{"/v1beta", "", "/models/test:generateContent"},
	} {
		t.Run(route.prefix+route.action, func(t *testing.T) {
			keys := "old-key"
			bindings := map[string][]string{keys: {"a"}}
			pool := aistudio.NewAccountPool([]*aistudio.Account{
				{ID: "a", Config: aistudio.AccountConfig{Enabled: true}, State: aistudio.AccountReady},
				{ID: "b", Config: aistudio.AccountConfig{Enabled: true}, State: aistudio.AccountReady},
			}, 1)
			pool.SetAPIKeyAccounts(bindings)
			var selected []string
			var channel aistudio.Channel
			service := generationTestService{generate: func(ctx context.Context, _ aistudio.GenerateRequest) (<-chan aistudio.Event, error) {
				channel = aistudio.ChannelFromContext(ctx)
				groups, err := pool.ClassifyCandidates(ctx, aistudio.AccountSelection{}, []string{"a", "b"})
				selected = groups.WarmReady
				if err != nil {
					return nil, err
				}
				return testEventStream(aistudio.Event{Kind: aistudio.EventText, Text: "ok"}, aistudio.Event{Kind: aistudio.EventFinish, FinishReason: "stop"}), nil
			}}
			handler := NewHandler(service, Config{APIKeyState: func() (string, map[string][]string) { return keys, bindings }})
			request := func(key, account string, status int) {
				t.Helper()
				selected, channel = nil, ""
				action, body := route.action, `{"contents":[{"parts":[{"text":"hi"}]}]}`
				if action == "" {
					action, body = "/chat/completions", `{"model":"test","messages":[{"role":"user","content":"hi"}]}`
				}
				r := httptest.NewRequest(http.MethodPost, route.prefix+action, strings.NewReader(body))
				if route.action == "" {
					r.Header.Set("Authorization", "Bearer "+key)
				} else {
					r.Header.Set("X-Goog-API-Key", key)
				}
				r.Header.Set("X-AIStudio-Account", account)
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if w.Code != status {
					t.Fatalf("account=%q status=%d, want %d: %s", account, w.Code, status, w.Body)
				}
				if status == http.StatusOK && (!slices.Equal(selected, []string{strings.TrimSpace(account)}) || channel != route.channel) {
					t.Fatalf("account header or fixed URL channel lost: accounts=%v channel=%s", selected, channel)
				}
			}
			request("old-key", " a ", http.StatusOK)
			request("old-key", "b", http.StatusBadRequest)
			keys, bindings = "new-key", map[string][]string{"new-key": {"b"}}
			pool.SetAPIKeyAccounts(bindings)
			removedKeyStatus := http.StatusUnauthorized
			if route.action != "" {
				removedKeyStatus = http.StatusBadRequest
			}
			request("old-key", "a", removedKeyStatus)
			request("new-key", "a", http.StatusBadRequest)
			request("new-key", "b", http.StatusOK)
		})
	}
}

type bodyReadSpy struct {
	io.ReadCloser
	reads int
}

func (body *bodyReadSpy) Read(buffer []byte) (int, error) {
	body.reads++
	return body.ReadCloser.Read(buffer)
}

func TestAuthenticationBeforeBodyCaptureAndDecoding(t *testing.T) {
	for _, route := range []struct {
		path   string
		status int
	}{
		{"/v1/chat/completions", http.StatusUnauthorized},
		{"/v1/models/test:generateContent", http.StatusBadRequest},
		{"/build/v1/models/test:generateContent", http.StatusBadRequest},
		{"/v1beta/models/test:generateContent", http.StatusBadRequest},
	} {
		t.Run(route.path, func(t *testing.T) {
			admin, ledger := &modelLogAdmin{}, &modelLogLedger{enabled: true}
			keyReads := 0
			handler := NewHandler(nil, Config{
				Admin: admin, Ledger: ledger, APIKey: "wrong-key", APIKeys: func() string { return "wrong-key" },
				APIKeyState: func() (string, map[string][]string) {
					keyReads++
					return "authorized-key", map[string][]string{"authorized-key": {"allowed-account"}}
				},
			})
			request := httptest.NewRequest(http.MethodPost, route.path, nil)
			body := &bodyReadSpy{ReadCloser: io.NopCloser(strings.NewReader("credential-secret"))}
			request.Body = body
			request.Header.Set("X-Goog-API-Key", "wrong-key")
			request.Header.Set("Content-Encoding", "gzip")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != route.status || body.reads != 0 || keyReads != 1 || admin.entry.Authorized || admin.entry.APIKey != "" || ledger.body.ID != "" {
				t.Fatalf("authentication read or captured an unadmitted body: status=%d reads=%d keys=%d entry=%+v body=%+v", response.Code, body.reads, keyReads, admin.entry, ledger.body)
			}
		})
	}
}

type modelLogAdmin struct {
	AdminService
	entry   AccessLog
	started AccessLog
}

func (admin *modelLogAdmin) RecordAccessStart(entry AccessLog) { admin.started = entry }

func (admin *modelLogAdmin) RecordAccessLog(entry AccessLog) {
	admin.entry = entry
}

func TestObservedCallsAtRequestFinish(t *testing.T) {
	metadata := &accessLogMetadata{account: "final", model: "answer", channel: "build", failureStatus: http.StatusTooManyRequests}
	begin := metadata.upstreamCallObserver()
	first := begin("first", "initial", "build", true, &aistudio.UpstreamGenerationParameters{MaxOutputTokens: new(int64(1024)), Temperature: new(0.9)})
	first("failed", false)
	first("completed", false)
	late := begin("final", "answer", "build", false, &aistudio.UpstreamGenerationParameters{MaxOutputTokens: new(int64(2048))})
	begin("final", "answer", "playground", false, nil)
	entry := metadata.finished(http.StatusOK, false)
	late("completed", false)
	want := []UpstreamCall{
		{Account: "first", Model: "initial", Channel: "build", State: "failed", Search: true},
		{Account: "final", Model: "answer", Channel: "build", State: "failed", RateLimited: true},
		{Account: "final", Model: "answer", Channel: "playground", State: "cancelled"},
	}
	if entry.Status != http.StatusTooManyRequests || !slices.Equal(entry.UpstreamCalls, want) {
		t.Fatalf("status=%d calls=%+v, want 429 and %+v", entry.Status, entry.UpstreamCalls, want)
	}
	if parameters := entry.Parameters; parameters == nil || parameters.Upstream.MaxOutputTokens == nil ||
		*parameters.Upstream.MaxOutputTokens != 2048 || parameters.Upstream.Temperature != nil {
		t.Fatalf("upstream parameters must match the latest generation call without merging earlier fields: %+v", parameters)
	}
	begin("final", "answer", "build", false, nil)
	if calls := metadata.finished(http.StatusOK, false).UpstreamCalls; calls[1].State != "completed" || calls[3].State != "cancelled" {
		t.Fatalf("same-target hedge inherited an already observed result: %+v", calls)
	}
}

type modelLogLedger struct {
	RequestLedger
	enabled bool
	body    RequestBody
}

func TestModelGroupResponseAndLogs(t *testing.T) {
	for _, route := range []struct{ path, body string }{
		{"/v1/responses", `{"model":"group","input":"hi"}`},
		{"/v1/responses", `{"model":"group","stream":true,"input":"hi"}`},
		{"/v1/chat/completions", `{"model":"group","messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/chat/completions", `{"model":"group","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/messages", `{"model":"group","max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/messages", `{"model":"group","stream":true,"max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`},
	} {
		t.Run(route.path+route.body, func(t *testing.T) {
			admin := &modelLogAdmin{}
			service := generationTestService{generate: func(ctx context.Context, _ aistudio.GenerateRequest) (<-chan aistudio.Event, error) {
				SetAccessLogModelGroup(ctx, "group")
				SetAccessLogTarget(ctx, "actual-model", "account")
				return testEventStream(
					aistudio.Event{Kind: aistudio.EventText, Text: "answer", ProviderModel: "actual-model"},
					aistudio.Event{Kind: aistudio.EventFinish, FinishReason: "stop", ProviderModel: "actual-model", Usage: &aistudio.Usage{InputTokens: 1, OutputTokens: 2, TotalTokens: 3}},
				), nil
			}}
			handler := NewHandler(service, Config{Admin: admin})
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, route.path, strings.NewReader(route.body)))
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"model":"actual-model"`) || strings.Contains(response.Body.String(), `"model":"group"`) {
				t.Fatalf("model group leaked into response: %d %s", response.Code, response.Body)
			}
			if admin.entry.ModelGroup != "group" || admin.entry.RequestedModel != "group" || admin.entry.ResponseModel != "actual-model" || admin.entry.Model != "actual-model" {
				t.Fatalf("merged log fields lost: %+v", admin.entry)
			}
		})
	}
}

func TestAccessLogMergedGenerationAndLiveUsage(t *testing.T) {
	metadata := &accessLogMetadata{}
	ctx := context.WithValue(t.Context(), accessLogContextKey{}, metadata)
	setAccessLogClientParameters(ctx, map[string]any{"temperature": new(0.7)})
	SetAccessLogGenerationConfig(ctx, aistudio.GenerationConfig{Temperature: new(0.8), MaxOutputTokens: new(int64(32))})
	AddAccessLogOutputMedia(ctx, 2, 3)
	SetAccessLogLiveDuration(ctx, 4, 5)
	entry := metadata.finished(http.StatusOK, false)
	if !entry.Generation || entry.Temperature != "0.8" || entry.MaxOutputTokens != "32" || entry.Parameters == nil || entry.Parameters.Client["temperature"] != 0.7 || entry.OutputImages != 2 || entry.OutputSongs != 3 || entry.AudioSeconds != 4 || entry.AudioVideoSeconds != 5 {
		t.Fatalf("merged generation/live measurements lost: %+v", entry)
	}
}

func (ledger *modelLogLedger) BodyCapture() bool { return ledger.enabled }

func (ledger *modelLogLedger) SaveBody(body RequestBody) { ledger.body = body }

type modelLogService struct {
	aistudio.Service
	err error
}

func (modelLogService) Models(context.Context) ([]aistudio.Model, error) {
	return nil, nil
}

func (service modelLogService) Generate(ctx context.Context, request aistudio.GenerateRequest) (<-chan aistudio.Event, error) {
	SetAccessLogTarget(ctx, request.Model, "")
	SetAccessLogTarget(ctx, "canonical-model", "account")
	SetAccessLogTarget(ctx, "provider-model", "account")
	if service.err != nil {
		return nil, service.err
	}
	events := make(chan aistudio.Event, 2)
	events <- aistudio.Event{Kind: aistudio.EventText, Text: "hello", ProviderModel: "provider-model"}
	events <- aistudio.Event{Kind: aistudio.EventFinish, FinishReason: "stop", ProviderModel: "provider-model"}
	close(events)
	return events, nil
}

func (service modelLogService) CreateDecision(ctx context.Context, _ aistudio.DecisionRequest) (aistudio.DecisionResult, error) {
	SetAccessLogTarget(ctx, "provider-decision", "account")
	return aistudio.DecisionResult{InputTokens: 3, TotalTokens: 3}, service.err
}

func TestAccessLogDecisionModels(t *testing.T) {
	for _, test := range []struct {
		name, questions, model string
		err                    error
		status                 int
	}{
		{"success", `{"q":{"type":"noul","instructions":"Is this useful?"}}`, "provider-decision", nil, http.StatusOK},
		{"upstream", `{"q":{"type":"noul","instructions":"Is this useful?"}}`, "provider-decision", errors.New("upstream unavailable"), http.StatusBadGateway},
		{"validation", `{}`, "", nil, http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			admin := &modelLogAdmin{}
			handler := NewHandler(modelLogService{err: test.err}, Config{Admin: admin})
			r := httptest.NewRequest(http.MethodPost, "/v1beta/decisions", strings.NewReader(`{"model":"models/requested-decision","input":"hi","questions":`+test.questions+`}`))
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != test.status || admin.entry.RequestedModel != "models/requested-decision" || admin.entry.Model != test.model || admin.entry.ResponseModel != "" {
				t.Fatalf("status=%d requested=%q target=%q response=%q: %s", w.Code, admin.entry.RequestedModel, admin.entry.Model, admin.entry.ResponseModel, w.Body)
			}
		})
	}
}

func TestAccessLogModels(t *testing.T) {
	for _, tc := range []struct {
		name, path, body, requested, response string
	}{
		{"chat", "/v1/chat/completions", `"model":"models/requested-alias","messages":[{"role":"user","content":"hi"}]`, "models/requested-alias", "models/requested-alias"},
		{"build-chat", "/build/v1/chat/completions", `"model":"models/requested-alias","messages":[{"role":"user","content":"hi"}]`, "models/requested-alias", "models/requested-alias"},
		{"responses", "/v1/responses", `"model":"models/requested-alias","input":"hi"`, "models/requested-alias", "models/requested-alias"},
		{"anthropic", "/v1/messages", `"model":"models/requested-alias","max_tokens":16,"messages":[{"role":"user","content":"hi"}]`, "models/requested-alias", "models/requested-alias"},
		{"interactions", "/v1beta/interactions", `"model":"models/requested-alias","input":"hi"`, "models/requested-alias", "requested-alias"},
		{"gemini", "/v1beta/models/requested-alias:generateContent", `"contents":[{"parts":[{"text":"hi"}]}]`, "requested-alias", ""},
	} {
		for _, stream := range []bool{false, true} {
			for _, capture := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/stream=%t/capture=%t", tc.name, stream, capture), func(t *testing.T) {
					admin := &modelLogAdmin{}
					ledger := &modelLogLedger{enabled: capture}
					handler := NewHandler(modelLogService{}, Config{Admin: admin, Ledger: ledger})
					path := tc.path
					if stream {
						path = strings.Replace(path, ":generateContent", ":streamGenerateContent", 1)
					}
					r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(fmt.Sprintf(`{%s,"stream":%t}`, tc.body, stream)))
					r.Header.Set("Content-Type", "application/json")
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, r)
					if w.Code != http.StatusOK {
						t.Fatalf("status=%d: %s", w.Code, w.Body)
					}
					entry := admin.entry
					if entry.RequestedModel != tc.requested || entry.ResponseModel != tc.response || entry.Model != "provider-model" {
						t.Fatalf("requested=%q response=%q target=%q", entry.RequestedModel, entry.ResponseModel, entry.Model)
					}
					if tc.response != "" && !strings.Contains(w.Body.String(), `"model":"`+tc.response+`"`) {
						t.Fatalf("logged model missing from emitted JSON: %s", w.Body)
					}
					if (ledger.body.Response != "") != capture {
						t.Fatalf("body capture=%t, body=%q", capture, ledger.body.Response)
					}
				})
			}
		}
	}
}

func TestAccessLogClientParameters(t *testing.T) {
	for _, test := range []struct {
		name, path, body string
		client           map[string]any
	}{
		{"chat", "/v1/chat/completions", `{"model":"test","messages":[{"role":"user","content":"hi"}],"temperature":0,"max_tokens":32,"max_completion_tokens":64,"reasoning_effort":"high","reasoning":{"effort":"medium"},"extra_body":{"google":{"thinking_config":{"thinking_level":"LOW","thinking_budget":-1}}}}`,
			map[string]any{"temperature": float64(0), "max_tokens": int64(32), "max_completion_tokens": int64(64), "reasoning_effort": "high", "reasoning.effort": "medium", "thinking_level": "LOW", "thinking_budget": int64(-1)}},
		{"responses", "/v1/responses", `{"model":"test","input":[{"role":"user","content":"hi"},{"type":"configuration_update","reasoning":{"effort":"low"}}],"max_output_tokens":64,"reasoning":{"effort":"high"}}`,
			map[string]any{"max_output_tokens": int64(64), "reasoning.effort": "high", "input.configuration_update.reasoning.effort": "low"}},
		{"gemini", "/v1beta/models/test:generateContent", `{"contents":[{"parts":[{"text":"hi"}]}],"generationConfig":{"topP":0.8,"thinkingConfig":{"thinkingBudget":-1}}}`,
			map[string]any{"top_p": 0.8, "thinking_budget": int64(-1)}},
		{"anthropic", "/v1/messages", `{"model":"test","messages":[{"role":"user","content":"hi"}],"max_tokens":16,"thinking":{"type":"disabled"}}`,
			map[string]any{"max_tokens": int64(16), "thinking.type": "disabled"}},
		{"interactions", "/v1beta/interactions", `{"model":"test","input":"hi","generation_config":{"thinking_level":"low"}}`,
			map[string]any{"thinking_level": "low"}},
		{"omitted", "/v1/chat/completions", `{"model":"test","messages":[{"role":"user","content":"hi"}]}`, map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			admin := &modelLogAdmin{}
			handler := NewHandler(modelLogService{}, Config{Admin: admin})
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body)))
			if w.Code != http.StatusOK {
				t.Fatalf("status=%d: %s", w.Code, w.Body)
			}
			for _, entry := range []AccessLog{admin.started, admin.entry} {
				parameters := entry.Parameters
				if parameters == nil || parameters.Client == nil || !maps.Equal(parameters.Client, test.client) || parameters.Upstream != (aistudio.UpstreamGenerationParameters{}) {
					t.Fatalf("parameters = %+v, want client %v and no upstream sends", parameters, test.client)
				}
			}
		})
	}
}

func TestAccessLogStreamMetricsPreserveParameters(t *testing.T) {
	metadata := &accessLogMetadata{}
	ctx := context.WithValue(t.Context(), accessLogContextKey{}, metadata)
	temperature := 0.5
	setAccessLogClientParameters(ctx, map[string]any{"temperature": &temperature})
	SetAccessLogNonStream(ctx)
	SetAccessLogStreamMetrics(ctx, false, 2*time.Second, 4, 1, 500*time.Millisecond)
	entry := metadata.finished(http.StatusOK, false)
	if !entry.NonStream || entry.LastOutput != 2*time.Second || entry.OutputChunks != 4 || entry.ReasoningChunks != 1 || entry.MaxChunkGap != 500*time.Millisecond {
		t.Fatalf("stream metrics = %+v", entry)
	}
	if entry.Parameters == nil || entry.Parameters.Client["temperature"] != temperature {
		t.Fatalf("logged parameters = %+v", entry.Parameters)
	}
}

func TestAccessLogModelsOnFailure(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		status           int
	}{
		{"upstream", "/v1/chat/completions", `{"model":"requested-alias","messages":[{"role":"user","content":"hi"}]}`, http.StatusBadGateway},
		{"validation", "/v1/embeddings", `{"model":"requested-alias","input":"hi","encoding_format":"invalid"}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			admin := &modelLogAdmin{}
			handler := NewHandler(modelLogService{err: errors.New("upstream unavailable")}, Config{Admin: admin})
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body)))
			if w.Code != tc.status || admin.entry.RequestedModel != "requested-alias" || admin.entry.ResponseModel != "" {
				t.Fatalf("status=%d requested=%q response=%q: %s", w.Code, admin.entry.RequestedModel, admin.entry.ResponseModel, w.Body)
			}
		})
	}
}

func TestAccessLogResponseModelAfterTruncatedStream(t *testing.T) {
	admin := &modelLogAdmin{}
	ledger := &modelLogLedger{enabled: true}
	handler := requestLoggingMiddleware(admin, requestBodyMiddleware(ledger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setAccessLogRequestedModel(r.Context(), "requested-alias")
		stream, err := openStream(w, sseHeartbeat)
		defer stream.stop()
		if err != nil {
			t.Fatal(err)
		}
		w = stream
		for _, frame := range []struct {
			event   string
			payload map[string]any
		}{
			{"", map[string]any{"model": "first-model"}},
			{"", map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": strings.Repeat("x", requestBodyLimit)}}}}},
			{"", map[string]any{"model": "models/final-model"}},
			{"", map[string]any{"provider_model": "not-the-response-model", "modelVersion": "not-model"}},
			{"response.output_item.added", map[string]any{"item": map[string]any{"model": "tool-model"}}},
			{"", map[string]any{"error": map[string]any{"model": "error-model"}}},
			{"", map[string]any{"model": nil}},
		} {
			if err := writeSSE(w, frame.event, frame.payload); err != nil {
				t.Fatal(err)
			}
		}
		stream.beat()
		if err := writeSSEText(w, "[DONE]"); err != nil {
			t.Fatal(err)
		}
	})))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	if admin.entry.RequestedModel != "requested-alias" || admin.entry.ResponseModel != "models/final-model" {
		t.Fatalf("requested=%q response=%q", admin.entry.RequestedModel, admin.entry.ResponseModel)
	}
	if len(ledger.body.Response) != requestBodyLimit || strings.Contains(ledger.body.Response, "final-model") {
		t.Fatal("expected the final model to be outside the saved response body")
	}
}

func TestAccessLogOrderedSSEResponseModel(t *testing.T) {
	metadata := &accessLogMetadata{}
	writer := &accessLogResponseWriter{ResponseWriter: httptest.NewRecorder(), metadata: metadata}
	payload := officialOrder("anthropic", map[string]any{
		"type": "message_start", "message": map[string]any{"model": "ordered-model"},
	})
	if err := writeSSE(writer, "message_start", payload); err != nil {
		t.Fatal(err)
	}
	if model := metadata.finished(http.StatusOK, false).ResponseModel; model != "ordered-model" {
		t.Fatalf("response model = %q", model)
	}
}

type modelLogFailedWriter struct{ http.ResponseWriter }

func (modelLogFailedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestAccessLogResponseModelRequiresSuccessfulWrite(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, encodeError := range []bool{false, true} {
			t.Run(fmt.Sprintf("stream=%t/encodeError=%t", stream, encodeError), func(t *testing.T) {
				metadata := &accessLogMetadata{responseModel: "previous-model"}
				var output http.ResponseWriter = httptest.NewRecorder()
				payload := map[string]any{"model": "unsent-model"}
				if encodeError {
					payload["invalid"] = make(chan int)
				} else {
					output = modelLogFailedWriter{ResponseWriter: output}
				}
				writer := &accessLogResponseWriter{ResponseWriter: output, metadata: metadata}
				if stream {
					if err := writeSSE(writer, "", payload); err == nil {
						t.Fatal("expected SSE write to fail")
					}
				} else {
					writeJSON(writer, http.StatusOK, payload)
				}
				if model := metadata.finished(http.StatusOK, false).ResponseModel; model != "previous-model" {
					t.Fatalf("captured unwritten model %q", model)
				}
			})
		}
	}
}

// TestDynamicAPIKeyHotReload 验证 PROXY_API_KEY 与 API_KEY_ACCOUNTS 热替换后对下一次请求立即生效，切换无密钥跨源拦截，且在途请求沿用准入时的账户范围快照
func TestDynamicAPIKeyHotReload(t *testing.T) {
	currentKey := ""
	currentAccounts := map[string][]string{"key-b": {"acct-b"}, "key-c": {"acct-c"}}
	keyState := func() (string, map[string][]string) { return currentKey, currentAccounts }
	pool := aistudio.NewAccountPool([]*aistudio.Account{
		{ID: "acct-b", State: aistudio.AccountReady, Config: aistudio.AccountConfig{Enabled: true}},
		{ID: "acct-c", State: aistudio.AccountReady, Config: aistudio.AccountConfig{Enabled: true}},
	}, 1)
	pool.SetAPIKeyAccounts(currentAccounts)
	var allowed []string
	var onAdmitted func()
	handler := authMiddleware(keyState, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if onAdmitted != nil {
			onAdmitted()
		}
		allowed = pool.ScopedSelection(r.Context(), aistudio.AccountSelection{}).AllowedAccountIDs
		w.WriteHeader(http.StatusOK)
	}))

	send := func(headers map[string]string) int {
		allowed = nil
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	// 1. 初始无密钥：免密放行，跨源浏览器请求被拒 401
	if code := send(nil); code != http.StatusOK || len(allowed) != 0 {
		t.Fatalf("empty key no-auth: code=%d allowed=%v", code, allowed)
	}
	if code := send(map[string]string{"Origin": "https://evil.example"}); code != http.StatusUnauthorized {
		t.Fatalf("empty key cross-origin: code=%d want 401", code)
	}

	// 2. 热切为多密钥：无密钥 401，匹配 key-b 放行且上下文按 key-b 限定账户，跨源 Origin 放行
	currentKey = "key-a, key-b"
	if code := send(nil); code != http.StatusUnauthorized {
		t.Fatalf("configured key without auth: code=%d want 401", code)
	}
	if code := send(map[string]string{"Authorization": "Bearer key-b", "Origin": "https://app.example"}); code != http.StatusOK || len(allowed) != 1 || allowed[0] != "acct-b" {
		t.Fatalf("configured key-b: code=%d allowed=%v", code, allowed)
	}

	// 3. 在途请求期间轮换掉 key-b 及其账户绑定：已准入请求仍沿用 acct-b 快照，不放宽到全号池
	onAdmitted = func() {
		currentKey = "key-c"
		currentAccounts = map[string][]string{"key-c": {"acct-c"}}
		pool.SetAPIKeyAccounts(currentAccounts)
	}
	if code := send(map[string]string{"Authorization": "Bearer key-b"}); code != http.StatusOK || len(allowed) != 1 || allowed[0] != "acct-b" {
		t.Fatalf("in-flight key-b after rotation: code=%d allowed=%v want [acct-b]", code, allowed)
	}
	onAdmitted = nil

	// 4. 轮换后新请求：旧 key-b 立即失效 401，新 key-c 立即放行并绑定 acct-c
	if code := send(map[string]string{"Authorization": "Bearer key-b"}); code != http.StatusUnauthorized {
		t.Fatalf("rotated old key-b: code=%d want 401", code)
	}
	if code := send(map[string]string{"Authorization": "Bearer key-c"}); code != http.StatusOK || len(allowed) != 1 || allowed[0] != "acct-c" {
		t.Fatalf("rotated new key-c: code=%d allowed=%v", code, allowed)
	}

	// 5. 热切回空密钥：免密恢复，跨源保护恢复
	currentKey = ""
	currentAccounts = nil
	pool.SetAPIKeyAccounts(nil)
	if code := send(nil); code != http.StatusOK || len(allowed) != 0 {
		t.Fatalf("cleared key: code=%d allowed=%v", code, allowed)
	}
	if code := send(map[string]string{"Origin": "https://evil.example"}); code != http.StatusUnauthorized {
		t.Fatalf("cleared key cross-origin: code=%d want 401", code)
	}
}

// TestSameOriginRequests 验证管理接口只放行同源页面与非浏览器请求，反向代理改写 Host 时以浏览器写明的来源为准
func TestSameOriginRequests(t *testing.T) {
	handler := sameOriginMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, item := range []struct {
		name, host, origin, site string
		want                     int
	}{
		{"直接访问", "127.0.0.1:2048", "http://127.0.0.1:2048", "same-origin", http.StatusNoContent},
		{"没有来源头", "127.0.0.1:2048", "", "", http.StatusNoContent},
		{"代理改写 Host", "127.0.0.1:2048", "https://example.com", "same-origin", http.StatusNoContent},
		{"代理保留 Host", "example.com", "https://example.com", "", http.StatusNoContent},
		{"其他站点", "example.com", "https://attacker.example", "cross-site", http.StatusForbidden},
		{"同一主域名的其他站点", "a.example.com", "https://b.example.com", "same-site", http.StatusForbidden},
		{"旧浏览器中的其他站点", "example.com", "https://attacker.example", "", http.StatusForbidden},
	} {
		request := httptest.NewRequest(http.MethodPost, "http://"+item.host+"/api/config", nil)
		if item.origin != "" {
			request.Header.Set("Origin", item.origin)
		}
		if item.site != "" {
			request.Header.Set("Sec-Fetch-Site", item.site)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != item.want {
			t.Errorf("%s 返回 %d，应为 %d", item.name, recorder.Code, item.want)
		}
	}
}

// TestRequestOrigin 验证返回给客户端的绝对地址带上反向代理声明的协议与子目录
func TestRequestOrigin(t *testing.T) {
	for _, item := range [][3]string{
		{"", "", "http://example.com"},
		{"https", "", "https://example.com"},
		{"https", "/ais", "https://example.com/ais"},
		{"https", "/ais/", "https://example.com/ais"},
		{"https", "/", "https://example.com"},
		{"https", "/outer, /inner", "https://example.com/outer"},
	} {
		request := httptest.NewRequest(http.MethodGet, "http://example.com/v1beta/files", nil)
		if item[0] != "" {
			request.Header.Set("X-Forwarded-Proto", item[0])
		}
		if item[1] != "" {
			request.Header.Set("X-Forwarded-Prefix", item[1])
		}
		if got := requestOrigin(request); got != item[2] {
			t.Errorf("X-Forwarded-Proto %q、X-Forwarded-Prefix %q 得到 %s，应为 %s", item[0], item[1], got, item[2])
		}
	}
}
