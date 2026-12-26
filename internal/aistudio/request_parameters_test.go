package aistudio

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestUpstreamGenerationParameters(t *testing.T) {
	request := GenerateRequest{
		Model: "test-model", Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "not a parameter"}}}},
		Config: GenerationConfig{Temperature: new(float64(0)), MaxOutputTokens: new(int64(90000)), ReasoningEffort: "xhigh"},
	}
	defaults := GenerationDefaults{
		MaxOutputTokens: 65536, MaxOutputTokensSupported: true, ContinuedOutputTokens: 65536,
		TopP: new(0.95), ThinkingLevel: true, ThinkingLevels: []int64{1, 3}, DefaultThinkingLevel: 3,
	}
	check := func(t *testing.T, rpc RPCRequest, want string) {
		t.Helper()
		ctx := ContextWithUpstreamCallObserver(t.Context(), func(account, model, channel string, search bool, parameters *UpstreamGenerationParameters) func(string, bool) {
			if account != "fixture" || model != "selected-model" || channel != "test" || !search {
				t.Fatalf("observed upstream target = %q/%q/%q", account, model, channel)
			}
			got, err := json.Marshal(parameters)
			if err != nil || string(got) != want {
				t.Fatalf("parameters = %s, want %s (err=%v)", got, want, err)
			}
			return func(string, bool) {}
		})
		lease := &AccountLease{account: &Account{Config: AccountConfig{Label: "fixture"}}, channel: Channel("test"), googleSearch: true}
		if beginUpstreamCall(ctx, lease, "selected-model", rpc) == nil {
			t.Fatal("upstream call was not observed")
		}
	}
	t.Run("playground", func(t *testing.T) {
		request := request
		request.Config.ThinkingBudget = new(int64(0))
		defaults := defaults
		defaults.ThinkingBudget = true
		for round, want := range []string{
			`{"temperature":0,"top_p":0.95,"max_output_tokens":32768,"thinking":"high","thinking_budget":0}`,
			`{"temperature":0,"top_p":0.95,"max_output_tokens":65536,"thinking":"high","thinking_budget":0}`,
		} {
			request.continuationRound = round
			body, _, err := EncodeGenerateContentRequest(request, defaults, RequestContext{})
			if err != nil {
				t.Fatal(err)
			}
			check(t, RPCRequest{Method: "GenerateContent", Body: body}, want)
		}
	})
	t.Run("build", func(t *testing.T) {
		var parameters UpstreamGenerationParameters
		path, body, err := encodeBuildGenerateRequest(request, defaults, false, true, &parameters)
		if err != nil {
			t.Fatal(err)
		}
		proxy, _, err := EncodeBuildProxyRequest(path, body, true)
		if err != nil {
			t.Fatal(err)
		}
		check(t, RPCRequest{Method: buildProxyUnaryMethod, Body: proxy, encodedParameters: &parameters},
			`{"temperature":0,"top_p":0.95,"max_output_tokens":65536,"thinking":"high"}`)
	})
	t.Run("interaction", func(t *testing.T) {
		model := Model{ID: request.Model, Capabilities: map[string]bool{"capability_code_23": true}}
		body, _, _, err := encodeInteractionRequest(request, model, defaults, ResolveInteractionRouting(2, false))
		if err != nil {
			t.Fatal(err)
		}
		check(t, RPCRequest{Method: "CreateInteractionStream", Body: body}, `{"top_p":0.95,"max_output_tokens":65536,"thinking":"high"}`)
	})
	t.Run("split-media", func(t *testing.T) {
		request := request
		request.Contents = []Content{{Role: RoleUser, Parts: []Part{
			{Text: "not a parameter"},
			{InlineData: NewLazyBlob("image/png", bytes.Repeat([]byte("YWJj"), 1024))},
		}}}
		body, _, parts, _, meta, err := encodeGenerateContentPrepared(request, defaults, RequestContext{})
		if err != nil || len(body) != 0 || len(parts) < 2 {
			t.Fatalf("expected split GenerateContent, body=%d bytes, parts=%d, err=%v", len(body), len(parts), err)
		}
		check(t, RPCRequest{Method: "GenerateContent", BodyParts: parts, Meta: meta},
			`{"temperature":0,"top_p":0.95,"max_output_tokens":32768,"thinking":"high"}`)
		model := Model{ID: request.Model, Capabilities: map[string]bool{"capability_code_23": true}}
		for _, method := range []string{"CreateInteractionStream", "CreateInteraction"} {
			route := ResolveInteractionRouting(2, method == "CreateInteraction")
			body, _, parts, _, _, parameters, err := encodeInteractionRequestParts(request, model, defaults, route)
			if err != nil || len(body) != 0 || len(parts) < 2 {
				t.Fatalf("expected split %s, body=%d bytes, parts=%d, err=%v", method, len(body), len(parts), err)
			}
			check(t, RPCRequest{Method: method, BodyParts: parts, encodedParameters: parameters},
				`{"top_p":0.95,"max_output_tokens":65536,"thinking":"high"}`)
		}
	})
	t.Run("assistant", func(t *testing.T) {
		request := request
		request.Config.ReasoningEffort = "low"
		target := assistantTarget{applet: "fixture", newApplet: true}
		body, _, err := EncodeAssistantRequest(request, defaults, target, "req")
		if err != nil {
			t.Fatal(err)
		}
		check(t, RPCRequest{Method: assistantStreamMethod, Body: body}, `{"thinking":"low"}`)
		body, _, err = EncodeLegacyAssistantRequest(request, defaults, target, "req")
		if err != nil {
			t.Fatal(err)
		}
		check(t, RPCRequest{Method: assistantOfflineMethod, Body: body}, `{"thinking":"low"}`)
	})
}
