package aistudio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestInteractionDispatchKeepsClientToolContract(t *testing.T) {
	model := Model{ID: "fixture", Capabilities: map[string]bool{"function_declarations": true}}
	name := "final"
	call := make([]any, 10)
	call[9] = []any{0, []any{nil, nil, nil, []any{"call-1", nil, []any{name}}}}
	end := make([]any, 12)
	end[11] = []any{0}
	finish := make([]any, 20)
	finish[19] = []any{[]any{nil, 3}}
	body, err := json.Marshal([]any{[]any{call, end, finish}})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := NewClient(ClientOptions{Protected: ProtectedTransportFunc(func(_ context.Context, request GenerateRequest, rpc RPCRequest) (*RPCResponse, error) {
		calls++
		if rpc.Method != "CreateInteractionStream" || len(request.Tools.Functions) != 1 || request.Tools.Functions[0].Name != name {
			t.Fatalf("method=%s functions=%+v", rpc.Method, request.Tools.Functions)
		}
		return &RPCResponse{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {JSONProtobufContentType}}, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})})
	setModel := func(defaults GenerationDefaults) {
		client.setModelCatalog("account", modelCatalog{models: []Model{model}, entries: map[string]modelEntry{model.ID: {model: model, defaults: defaults}}})
	}
	setModel(GenerationDefaults{InteractionModel: true})
	request := GenerateRequest{
		AccountID: "account", Model: model.ID, Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "fixture"}}}},
		Tools: Tools{Functions: []FunctionDeclaration{{Name: name}}, ToolConfig: ToolConfig{Mode: "required"}},
	}
	events, err := client.Generate(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	var got []Event
	for event := range events {
		got = append(got, event)
	}
	if len(got) != 2 || got[0].Kind != EventToolCall || got[0].FunctionCall == nil || got[0].FunctionCall.Name != name || got[1].Kind != EventFinish {
		t.Fatalf("client function not preserved: %+v", got)
	}
	request.AntiTruncation = true
	for _, route := range []GenerationDefaults{{InteractionAgent: true}, {InteractionAgent: true, InteractionTask: true}, {InteractionModel: true}, {InteractionModel: true, InteractionTask: true}} {
		setModel(route)
		if events, err := client.Generate(t.Context(), request); !errors.Is(err, ErrInvalidArgument) || events != nil || calls != 1 {
			t.Fatalf("route=%v events=%v err=%v calls=%d", route, events, err, calls)
		}
	}
}

func TestGenerateContentOverrideOnlyChangesModelTasksForSelectedAccounts(t *testing.T) {
	pool := NewAccountPool(nil, 1)
	pool.SetGenerateContentAccounts([]string{"selected"})
	selected := AccountLease{pool: pool, account: &Account{ID: "selected"}}
	other := AccountLease{pool: pool, account: &Account{ID: "other"}}
	task := ResolveInteractionRouting(2, true)
	if got := selected.routeFor(task); got.Method != InteractionMethodGenerateContent || got.Target != InteractionTargetNone {
		t.Fatalf("configured model task route = %+v", got)
	}
	if got := other.routeFor(task); got != task {
		t.Fatalf("unconfigured model task route = %+v, want %+v", got, task)
	}
	for _, unchanged := range []InteractionRouting{ResolveInteractionRouting(1, true), ResolveInteractionRouting(2, false)} {
		if got := selected.routeFor(unchanged); got != unchanged {
			t.Fatalf("route = %+v, want %+v", got, unchanged)
		}
	}
	pool.SetGenerateContentAccounts(nil)
	if got := selected.routeFor(task); got != task {
		t.Fatalf("route after clearing override = %+v, want %+v", got, task)
	}
}

func TestInteractionOrphanToolResultAndContinuation(t *testing.T) {
	result := FunctionResult{ID: "call_1", Name: "lookup", Content: json.RawMessage(`{"found":true}`)}
	contents := []Content{{Role: RoleTool, Parts: []Part{{FunctionResult: &result}}}}
	steps, binding, _, err := encodeInteractionSteps(contents, true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || len(steps[0].([]any)) != 1 || len(binding) != 1 ||
		len(binding[0].Parts) != 1 || !strings.Contains(binding[0].Parts[0].Text, "lookup") {
		t.Fatalf("orphan result should become input text, steps=%v binding=%+v", steps, binding)
	}
	result.Name = ""
	steps, binding, _, err = encodeInteractionSteps(contents, true, true, map[string]string{"call_1": "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	want, err := encodeInteractionFunctionResult(&result, "call_1", "lookup", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || !reflect.DeepEqual(steps[0], want) || len(binding) != 0 {
		t.Fatalf("continuation should reuse prior call name, steps=%v binding=%+v", steps, binding)
	}
}

// listModelRowWithField79 构造带指定 field 79 的最小 ListModels 模型行用于核对官网路由换算
func listModelRowWithField79(id string, field79 any, extraCaps ...int64) []any {
	row := make([]any, 79)
	row[0] = "models/" + id
	row[3] = id
	row[6] = 65536
	row[7] = []any{"generateContent", "countTokens"}
	caps := append([]int64{1, 8, 9, 10, 12, 13, 25, 52, 64}, extraCaps...)
	row[64] = caps
	row[71] = []any{nil, nil, nil, nil, nil, 3, []any{1, 2, 3, 5}}
	row[78] = field79
	return row
}

// TestSpeechStreamUsesGenerateContentWithVoice 核对目录标为流式模型目标的语音模型走 GenerateContent，并在 generation config 索引 15 带上音色
func TestSpeechStreamUsesGenerateContentWithVoice(t *testing.T) {
	row := listModelRowWithField79("gemini-3.8-flash-tts", []any{nil, nil, nil, 2}, 37)
	raw, err := json.Marshal([]any{[]any{row}})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := parseModelCatalog(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	entry := catalog.entries["gemini-3.8-flash-tts"]
	route := interactionRouting(entry.model, entry.defaults, ChannelPlayground)
	if route.Method != InteractionMethodGenerateContent {
		t.Fatalf("speech route=%+v", route)
	}
	wire, err := buildGenerateContentWire(GenerateRequest{
		Model:    entry.model.ID,
		Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "Hello"}}}},
		Config:   GenerationConfig{SpeechConfig: &SpeechConfig{VoiceName: "Charon"}},
	}, entry.defaults, RequestContext{})
	if err != nil {
		t.Fatal(err)
	}
	config := wire[3].([]any)
	if len(config) <= 15 || !reflect.DeepEqual(config[15], []any{[]any{[]any{"Charon"}}}) {
		t.Fatalf("generationConfig=%v", config)
	}
}

// TestField79InteractionRoutingMatrix 按官网 m=_b 四个谓词（_.Ol/_.Pl/Rl/_.Sl）核对 field 79 全部 kind 与 background 组合的选路、能力标记与编码信封目标槽位
func TestField79InteractionRoutingMatrix(t *testing.T) {
	cases := []struct {
		name           string
		field79        any
		wantMethod     InteractionMethod
		wantTarget     InteractionTarget
		wantInteract   bool
		wantStream     bool
		wantTask       bool
		wantAgent      bool
		wantModel      bool
		wantAgentModel string
	}{
		{
			name:       "nil field79 uses GenerateContent",
			field79:    nil,
			wantMethod: InteractionMethodGenerateContent,
			wantTarget: InteractionTargetNone,
		},
		{
			name:       "empty field79 uses GenerateContent",
			field79:    []any{},
			wantMethod: InteractionMethodGenerateContent,
			wantTarget: InteractionTargetNone,
		},
		{
			name:       "kind=0 background=false uses GenerateContent",
			field79:    []any{nil, nil, nil, 0},
			wantMethod: InteractionMethodGenerateContent,
			wantTarget: InteractionTargetNone,
		},
		{
			name:       "kind=nil background=true uses GenerateContent",
			field79:    []any{nil, nil, 1},
			wantMethod: InteractionMethodGenerateContent,
			wantTarget: InteractionTargetNone,
		},
		{
			name:       "kind=0 background=true uses GenerateContent",
			field79:    []any{nil, nil, 1, 0},
			wantMethod: InteractionMethodGenerateContent,
			wantTarget: InteractionTargetNone,
		},
		{
			name:       "unknown kind=3 background=false uses GenerateContent",
			field79:    []any{nil, nil, nil, 3},
			wantMethod: InteractionMethodGenerateContent,
			wantTarget: InteractionTargetNone,
		},
		{
			name:       "unknown kind=3 background=true uses GenerateContent",
			field79:    []any{nil, nil, 1, 3},
			wantMethod: InteractionMethodGenerateContent,
			wantTarget: InteractionTargetNone,
		},
		{
			name:         "kind=2 background=false routes to CreateInteractionStream model target",
			field79:      []any{nil, nil, nil, 2},
			wantMethod:   InteractionMethodCreateInteractionStream,
			wantTarget:   InteractionTargetModel,
			wantInteract: true,
			wantStream:   true,
			wantModel:    true,
		},
		{
			name:         "kind=2 background=true routes to CreateInteraction model target",
			field79:      []any{nil, nil, 1, 2},
			wantMethod:   InteractionMethodCreateInteraction,
			wantTarget:   InteractionTargetModel,
			wantInteract: true,
			wantTask:     true,
			wantModel:    true,
		},
		{
			name:         "kind=1 background=false routes to CreateInteractionStream agent target",
			field79:      []any{nil, nil, nil, 1},
			wantMethod:   InteractionMethodCreateInteractionStream,
			wantTarget:   InteractionTargetAgent,
			wantInteract: true,
			wantStream:   true,
			wantAgent:    true,
		},
		{
			name:           "kind=1 background=true routes to CreateInteraction agent target",
			field79:        []any{nil, nil, 1, 1, 1, "models/gemini-3.8-flash"},
			wantMethod:     InteractionMethodCreateInteraction,
			wantTarget:     InteractionTargetAgent,
			wantInteract:   true,
			wantTask:       true,
			wantAgent:      true,
			wantAgentModel: "gemini-3.8-flash",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal([]any{[]any{listModelRowWithField79("gemini-4-hydrogen", tc.field79)}})
			if err != nil {
				t.Fatal(err)
			}
			catalog, err := parseModelCatalog(strings.NewReader(string(raw)))
			if err != nil {
				t.Fatal(err)
			}
			entry := catalog.entries["gemini-4-hydrogen"]
			route := interactionRouting(entry.model, entry.defaults, ChannelPlayground)
			if route.Method != tc.wantMethod || route.Target != tc.wantTarget {
				t.Fatalf("route=%+v want={Method:%s Target:%s}", route, tc.wantMethod, tc.wantTarget)
			}
			if entry.model.Capabilities["interactions_api"] != tc.wantInteract ||
				entry.model.Capabilities["interaction_stream"] != tc.wantStream ||
				entry.model.Capabilities["interaction_task"] != tc.wantTask ||
				entry.model.Capabilities["interaction_agent"] != tc.wantAgent ||
				entry.model.Capabilities["interaction_model"] != tc.wantModel {
				t.Fatalf("caps=%v", entry.model.Capabilities)
			}
			if entry.defaults.InteractionStream != tc.wantStream ||
				entry.defaults.InteractionTask != tc.wantTask ||
				entry.defaults.InteractionAgent != tc.wantAgent ||
				entry.defaults.InteractionModel != tc.wantModel {
				t.Fatalf("defaults=%+v", entry.defaults)
			}
			if entry.model.AgentModel != tc.wantAgentModel {
				t.Fatalf("agentModel=%q want=%q", entry.model.AgentModel, tc.wantAgentModel)
			}
			if tc.wantInteract {
				body, _, _, _, _, _, err := encodeInteractionRequestParts(GenerateRequest{
					Model:    "gemini-4-hydrogen",
					Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "hello"}}}},
				}, entry.model, entry.defaults, route)
				if err != nil {
					t.Fatal(err)
				}
				var wire []any
				if err := json.Unmarshal(body, &wire); err != nil {
					t.Fatal(err)
				}
				if tc.wantStream && (wire[0] != float64(1) || wire[2] != nil) {
					t.Fatalf("stream envelope=%v", wire[:3])
				}
				if tc.wantTask && (wire[0] != nil || wire[2] != float64(1)) {
					t.Fatalf("task envelope=%v", wire[:3])
				}
				interaction := wire[3].([]any)
				if tc.wantModel && (interaction[17] == nil || interaction[18] != nil) {
					t.Fatalf("expected model target in index 17, got [17]=%v [18]=%v", interaction[17], interaction[18])
				}
				if tc.wantAgent && (interaction[17] != nil || interaction[18] == nil) {
					t.Fatalf("expected agent target in index 18, got [17]=%v [18]=%v", interaction[17], interaction[18])
				}
			}
			// Build 通道始终走 GenerateContent
			if buildRoute := interactionRouting(entry.model, entry.defaults, ChannelBuild); buildRoute.Method != InteractionMethodGenerateContent || buildRoute.Target != InteractionTargetNone {
				t.Fatalf("build route=%+v", buildRoute)
			}
		})
	}
}

// TestCreateInteractionModelTargetMatchesOfficialShape 对照 2026-11-24 官网 gemini-4-hydrogen 现场核对模型目标、思考档位 1-5、多轮历史、原生工具步骤与省略 field 54
func TestCreateInteractionModelTargetMatchesOfficialShape(t *testing.T) {
	raw, err := json.Marshal([]any{[]any{listModelRowWithField79("gemini-4-hydrogen", []any{nil, nil, 1, 2})}})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := parseModelCatalog(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	entry := catalog.entries["gemini-4-hydrogen"]
	route := interactionRouting(entry.model, entry.defaults, ChannelPlayground)

	// Turn 1 对照官网现场：默认 High(4) 思考、Google Search、无 field 54、模型名写 interaction[17] 带 models/ 前缀、interaction[18] 为 nil
	body, _, _, _, binding, _, err := encodeInteractionRequestParts(GenerateRequest{
		Model:    "gemini-4-hydrogen",
		Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "Reply with the single word OK."}}}},
		Tools:    Tools{Google: []string{"google_search"}},
	}, entry.model, entry.defaults, route)
	if err != nil {
		t.Fatal(err)
	}
	var got []any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	wantInteraction := make([]any, 27)
	wantInteraction[7] = []any{[]any{nil, nil, nil, nil, nil, []any{}}}
	wantInteraction[17] = []any{"models/gemini-4-hydrogen", []any{nil, nil, nil, nil, nil, float64(4), float64(1), float64(65536)}}
	wantInteraction[26] = []any{[]any{[]any{[]any{[]any{[]any{[]any{"Reply with the single word OK."}}}}}}}
	want := []any{nil, float64(1), float64(1), wantInteraction, nil, float64(1)}
	if !reflect.DeepEqual(got, want) {
		wantJSON, _ := json.Marshal(want)
		t.Fatalf("\n got=%s\nwant=%s", body, wantJSON)
	}
	if digest, err := bindingDigest(binding); err != nil || digest != sha256Hex("Reply with the single word OK.") {
		t.Fatalf("binding=%q err=%v", digest, err)
	}

	// Turn 2 对照官网续接现场：带 previous_interaction_id 写 interaction[16]，只发最后模型轮后的新输入
	prevID := "v1_ChcwRVFGYTVPb0JLZVZtdGtQMk1YR2lBMBIXMEVRRmE1T29CS2VWbXRrUDJNWEdpQTA"
	body, _, _, _, binding, _, err = encodeInteractionRequestParts(GenerateRequest{
		Model:                 "gemini-4-hydrogen",
		PreviousInteractionID: prevID,
		Contents: []Content{
			{Role: RoleUser, Parts: []Part{{Text: "Reply with the single word OK."}}},
			{Role: RoleAssistant, Parts: []Part{{Text: "OK"}}},
			{Role: RoleUser, Parts: []Part{{Text: "Now reply with the single word YES."}}},
		},
		Tools: Tools{Google: []string{"google_search"}},
	}, entry.model, entry.defaults, route)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	wantInteraction[16] = prevID
	wantInteraction[26] = []any{[]any{[]any{[]any{[]any{[]any{[]any{"Now reply with the single word YES."}}}}}}}
	if !reflect.DeepEqual(got, want) {
		wantJSON, _ := json.Marshal(want)
		t.Fatalf("Turn 2\n got=%s\nwant=%s", body, wantJSON)
	}
	if digest, err := bindingDigest(binding); err != nil || digest != sha256Hex("Now reply with the single word YES.") {
		t.Fatalf("Turn 2 binding=%q err=%v", digest, err)
	}

	// Turn 3 Low(2) 与 ExtraHigh(5) 思考档位对照官网 hLb/mMb 枚举映射
	for effort, wantLevel := range map[string]float64{"low": 2, "medium": 3, "high": 4, "xhigh": 5, "extra_high": 5, "max": 5} {
		body, _, _, _, _, _, err := encodeInteractionRequestParts(GenerateRequest{
			Model:    "gemini-4-hydrogen",
			Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "hi"}}}},
			Config:   GenerationConfig{ReasoningEffort: effort},
		}, entry.model, entry.defaults, route)
		if err != nil {
			t.Fatalf("effort=%s: %v", effort, err)
		}
		var wire []any
		if err := json.Unmarshal(body, &wire); err != nil {
			t.Fatal(err)
		}
		interaction := wire[3].([]any)
		if len(interaction) != 27 {
			t.Fatalf("effort=%s interaction len=%d, want 27 (no field 54)", effort, len(interaction))
		}
		cfg := interaction[17].([]any)[1].([]any)
		if cfg[5] != wantLevel || cfg[6] != float64(1) || cfg[7] != float64(65536) || len(cfg) != 8 {
			t.Fatalf("effort=%s genConfig=%v", effort, cfg)
		}
	}

	// 无 previous_interaction_id 时保留多轮 user+model 与原生工具步骤，且工具步骤不参与 WAA binding（对齐官网 wLb + $qb + _.Aub）
	body, _, _, _, binding, _, err = encodeInteractionRequestParts(GenerateRequest{
		Model: "gemini-4-hydrogen",
		Contents: []Content{
			{Role: RoleUser, Parts: []Part{{Text: "Remember code 7391 and check weather."}}},
			{Role: RoleAssistant, Parts: []Part{
				{Thought: true, Text: "thinking"},
				{ThoughtSignature: "EtMCCtAC"},
				{FunctionCall: &FunctionCall{ID: "call_1", Name: "get_weather", Arguments: json.RawMessage(`{"city":"Tokyo"}`)}},
			}},
			{Role: RoleTool, Parts: []Part{
				{FunctionResult: &FunctionResult{ID: "call_1", Content: json.RawMessage(`{"temp":22}`)}},
			}},
			{Role: RoleAssistant, Parts: []Part{{Text: "Noted 7391. Tokyo is 22C."}}},
			{Role: RoleUser, Parts: []Part{{Text: "What code?"}}},
		},
	}, entry.model, entry.defaults, route)
	if err != nil {
		t.Fatal(err)
	}
	var multi []any
	if err := json.Unmarshal(body, &multi); err != nil {
		t.Fatal(err)
	}
	steps := multi[3].([]any)[26].([]any)[0].([]any)
	if len(steps) != 6 {
		t.Fatalf("expected 6 steps (user, thought, tool_call, tool_result, model, user), got %d: %s", len(steps), body)
	}
	// 上游接受函数调用历史的前提是调用之前带思考步骤签名 Ww field 3 MZa field 1（官网流中签名所在的思考步骤）
	if !reflect.DeepEqual(steps[1], []any{nil, nil, []any{"EtMCCtAC"}}) {
		t.Fatalf("thought step=%v, want signature step before tool_call: %s", steps[1], body)
	}
	if steps[0].([]any)[0] == nil || steps[2].([]any)[3] == nil || steps[3].([]any)[4] == nil || steps[4].([]any)[1] == nil || steps[5].([]any)[0] == nil {
		t.Fatalf("step kinds mismatch: %s", body)
	}
	// WAA binding 仅含 user/model 文本，不含 tool_call/tool_result
	if digest, err := bindingDigest(binding); err != nil || digest != sha256Hex("Remember code 7391 and check weather. Noted 7391. Tokyo is 22C. What code?") {
		t.Fatalf("binding=%q err=%v", digest, err)
	}

	// 客户端没有回传签名的函数调用历史以占位签名步骤开头，上游现场接受该形状
	body, _, _, _, _, _, err = encodeInteractionRequestParts(GenerateRequest{
		Model: "gemini-4-hydrogen",
		Contents: []Content{
			{Role: RoleUser, Parts: []Part{{Text: "Check weather."}}},
			{Role: RoleAssistant, Parts: []Part{
				{FunctionCall: &FunctionCall{ID: "call_1", Name: "get_weather", Arguments: json.RawMessage(`{"city":"Tokyo"}`)}},
				{FunctionCall: &FunctionCall{ID: "call_2", Name: "get_weather", Arguments: json.RawMessage(`{"city":"Osaka"}`)}},
			}},
			{Role: RoleTool, Parts: []Part{
				{FunctionResult: &FunctionResult{ID: "call_1", Content: json.RawMessage(`{"temp":22}`)}},
				{FunctionResult: &FunctionResult{ID: "call_2", Content: json.RawMessage(`{"temp":25}`)}},
			}},
		},
	}, entry.model, entry.defaults, route)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &multi); err != nil {
		t.Fatal(err)
	}
	steps = multi[3].([]any)[26].([]any)[0].([]any)
	if len(steps) != 6 || !reflect.DeepEqual(steps[1], []any{nil, nil, []any{"skip_thought_signature_validator"}}) || steps[2].([]any)[3] == nil || steps[3].([]any)[3] == nil {
		t.Fatalf("unsigned parallel calls: %s", body)
	}
}

// TestInteractionToolsMatchesSupportedTools 核对 Interaction 模型放行的内置工具都能由 interactionTools 编码，并核对搜索的 Tool field 6 (cLa) 编码
func TestInteractionToolsMatchesSupportedTools(t *testing.T) {
	model := Model{
		ID: "gemini-nano-banana-3",
		Capabilities: map[string]bool{
			"interactions_api":   true,
			"interaction_stream": true,
			"interaction_model":  true,
			"code_execution":     true,
			"google_search":      true,
			"image_search":       true,
			"browse":             true,
			"google_maps":        true,
		},
	}
	latitude, longitude := 35.6, 139.7
	for _, tc := range []struct {
		name  string
		tools Tools
		want  []any
	}{
		{
			name:  "code_execution",
			tools: Tools{Google: []string{"code_execution"}},
			want:  []any{[]any{nil, []any{}}},
		},
		{
			name:  "url_context",
			tools: Tools{Google: []string{"url_context"}},
			want:  []any{[]any{nil, nil, []any{}}},
		},
		{
			name:  "web only",
			tools: Tools{Google: []string{"google_search"}, GoogleSearch: &GoogleSearchOptions{WebSearch: true}},
			want:  []any{[]any{nil, nil, nil, nil, nil, []any{}}},
		},
		{
			name:  "image only",
			tools: Tools{Google: []string{"image_search"}, GoogleSearch: &GoogleSearchOptions{ImageSearch: true}},
			want:  []any{[]any{nil, nil, nil, nil, nil, []any{[]int64{2}}}},
		},
		{
			name:  "web and image",
			tools: Tools{Google: []string{"google_search", "image_search"}, GoogleSearch: &GoogleSearchOptions{WebSearch: true, ImageSearch: true}},
			want:  []any{[]any{nil, nil, nil, nil, nil, []any{[]int64{1, 2}}}},
		},
		{
			name:  "google_maps",
			tools: Tools{Google: []string{"google_maps"}, ToolConfig: ToolConfig{Retrieval: &RetrievalConfig{Latitude: &latitude, Longitude: &longitude}}},
			want:  []any{[]any{nil, nil, nil, nil, nil, nil, nil, []any{nil, latitude, longitude}}},
		},
		{
			name:  "computer_use",
			tools: Tools{ComputerUse: &ComputerUse{Environment: "ENVIRONMENT_BROWSER", ExcludedPredefinedFunctions: []string{"navigate"}}},
			want:  []any{[]any{nil, nil, nil, []any{int64(1), []string{"navigate"}}}},
		},
		{
			name:  "mcp_server",
			tools: Tools{MCPServers: []MCPServer{{Name: "wiki", URL: "https://mcp.example/mcp", Headers: map[string]string{"X-B": "2", "X-A": "1"}, AllowedTools: []string{"read"}}}},
			want: []any{[]any{nil, nil, nil, nil, []any{
				"wiki", "https://mcp.example/mcp", []any{[]any{"X-A", "1"}, []any{"X-B", "2"}}, []any{[]any{nil, []string{"read"}}},
			}}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filtered, err := supportedTools(tc.tools, model)
			if err != nil {
				t.Fatal(err)
			}
			got, err := interactionTools(filtered, model, false)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got=%#v want=%#v", got, tc.want)
			}
		})
	}
}
