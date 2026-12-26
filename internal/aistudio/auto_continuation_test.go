package aistudio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
)

type continuationEOFReader struct {
	io.Reader
	atEOF func()
}

func (reader *continuationEOFReader) Read(data []byte) (int, error) {
	n, err := reader.Reader.Read(data)
	if err == io.EOF && reader.atEOF != nil {
		reader.atEOF()
		reader.atEOF = nil
	}
	return n, err
}

func TestAutoContinuationPolicy(t *testing.T) {
	for _, test := range []struct {
		name            string
		disabled        bool
		noMaxCapability bool
		segmented       bool
		finish          int
		token           string
		change          string
		wantCalls       int
		wantFinish      string
		wantError       bool
	}{
		{name: "default-enabled-explicit", finish: 22, token: "next", wantCalls: 2, wantFinish: "stop"},
		{name: "default-enabled-segmented", segmented: true, finish: 22, token: "next", wantCalls: 2, wantFinish: "stop"},
		{name: "default-enabled-max-tokens", finish: 2, token: "next", wantCalls: 2, wantFinish: "stop"},
		{name: "enabled-requires-token", finish: 22, wantCalls: 1, wantError: true},
		{name: "disabled-explicit", disabled: true, finish: 22, token: "next", wantCalls: 1, wantFinish: "continuation"},
		{name: "disabled-explicit-without-token", disabled: true, finish: 22, wantCalls: 1, wantFinish: "continuation"},
		{name: "disabled-max-tokens", disabled: true, finish: 2, token: "next", wantCalls: 1, wantFinish: "max_tokens"},
		{name: "disabled-max-tokens-without-token", disabled: true, finish: 2, wantCalls: 1, wantFinish: "max_tokens"},
		{name: "disabled-normal-stop", disabled: true, finish: 1, token: "next", wantCalls: 1, wantFinish: "stop"},
		{name: "disable-before-next-explicit", finish: 22, token: "next", change: "disable", wantCalls: 1, wantFinish: "continuation"},
		{name: "disable-before-next-max-tokens", finish: 2, token: "next", change: "disable", wantCalls: 1, wantFinish: "continuation"},
		{name: "disable-before-missing-token-check", finish: 22, change: "disable", wantCalls: 1, wantFinish: "continuation"},
		{name: "disable-in-continuation-observer", finish: 22, token: "next", change: "observer", wantCalls: 1, wantFinish: "continuation"},
		{name: "disable-in-segmented-continuation-observer", segmented: true, finish: 22, token: "next", change: "observer", wantCalls: 1, wantFinish: "continuation"},
		{name: "enabling-does-not-upgrade-single-round", disabled: true, finish: 22, token: "next", change: "enable", wantCalls: 1, wantFinish: "continuation"},
		{name: "no-max-capability-explicit", noMaxCapability: true, finish: 22, token: "next", wantCalls: 2, wantFinish: "stop"},
		{name: "no-max-capability-max-tokens", noMaxCapability: true, finish: 2, token: "next", wantCalls: 1, wantFinish: "max_tokens"},
		{name: "no-max-capability-disabled", noMaxCapability: true, disabled: true, finish: 22, token: "next", wantCalls: 1, wantFinish: "continuation"},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			var client *Client
			client = NewClient(ClientOptions{Protected: ProtectedTransportFunc(func(_ context.Context, request GenerateRequest, rpc RPCRequest) (*RPCResponse, error) {
				calls++
				if calls > 2 {
					t.Fatal("unexpected additional upstream request")
				}
				if calls == 1 && request.continuationProof != "" || calls == 2 && request.continuationProof != "!first-round" {
					t.Fatalf("continuation did not reuse its first-round proof: %q", request.continuationProof)
				}
				wireBody := rpc.Body
				if test.segmented {
					if len(wireBody) != 0 || rpc.ProofPart < 0 || rpc.ProofPart >= len(rpc.BodyParts) || string(rpc.BodyParts[rpc.ProofPart]) != "null" {
						t.Fatalf("segmented round %d lost its proof slot: %d bytes, proof part %d of %d", calls, len(wireBody), rpc.ProofPart, len(rpc.BodyParts))
					}
					if rpc.Meta == nil || rpc.Meta.LastUserPrompt != "hello" || rpc.Meta.LastUserInlineImgs != 1 {
						t.Fatalf("segmented round %d lost its metadata: %+v", calls, rpc.Meta)
					}
					wireBody = bytes.Join(rpc.BodyParts, nil)
				}
				var wire []any
				if err := json.Unmarshal(wireBody, &wire); err != nil {
					t.Fatal(err)
				}
				settings := wire[3].([]any)
				if test.noMaxCapability && valueAt(settings, 3) != nil {
					t.Fatalf("request sent max output tokens without capability 64: %s", wireBody)
				}
				if test.disabled {
					if valueAt(wire, 10) != float64(1) || valueAt(settings, 45) != nil || valueAt(wire, 16) != nil {
						t.Fatalf("disabled request declared continuation: %s", wireBody)
					}
					if !test.noMaxCapability && valueAt(settings, 3) != float64(officialContinuationStep) {
						t.Fatalf("disabled request exceeded single-round limit: %v", valueAt(settings, 3))
					}
				} else {
					if valueAt(wire, 10) != nil || valueAt(settings, 45) != float64(1) {
						t.Fatalf("enabled request lost continuation flags: %s", wireBody)
					}
					if calls == 2 && (valueAt(wire, 16) != "next" || !test.noMaxCapability && valueAt(settings, 3) != float64(2*officialContinuationStep)) {
						t.Fatalf("next round lost token or cumulative limit: %s", wireBody)
					}
				}
				candidate := make([]any, 9)
				candidate[1], candidate[8] = test.finish, test.token
				if calls == 2 {
					candidate[1], candidate[8] = 1, nil
				}
				frame := []any{[]any{candidate}}
				body, err := json.Marshal([]any{[]any{frame}})
				if err != nil {
					t.Fatal(err)
				}
				var reader io.Reader = bytes.NewReader(body)
				if calls == 1 && (test.change == "disable" || test.change == "enable") {
					reader = &continuationEOFReader{Reader: reader, atEOF: func() { client.SetAutoContinuation(test.change == "enable") }}
				}
				return &RPCResponse{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {JSONProtobufContentType}}, Body: io.NopCloser(reader), Proof: "!first-round"}, nil
			})})
			if test.disabled {
				NewPooledService(NewAccountPool(nil, 1), client).SetAutoContinuation(false)
			}
			limit := int64(2 * officialContinuationStep)
			request := GenerateRequest{
				Model: "test", Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "hello"}}}},
				Config: GenerationConfig{MaxOutputTokens: &limit},
			}
			if test.segmented {
				image := NewLazyBlob("image/png", bytes.Repeat([]byte("YWJj"), 1024))
				request.Contents[0].Parts = append(request.Contents[0].Parts, Part{InlineData: image})
			}
			entry := modelEntry{defaults: GenerationDefaults{MaxOutputTokens: officialContinuationStep, MaxOutputTokensSupported: !test.noMaxCapability, ContinuedOutputTokens: limit}}
			ctx := t.Context()
			if test.change == "observer" {
				ctx = ContextWithContinuationObserver(ctx, func() { client.SetAutoContinuation(false) })
			}
			response, decode, err := client.sendPlayground(ctx, request, entry, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			finish := ""
			err = decode(response.Body, func(event Event) error {
				if event.Kind == EventFinish {
					finish = event.FinishReason
				}
				return nil
			})
			if test.wantError {
				var protocol *ProtocolEvidenceError
				if !errors.As(err, &protocol) {
					t.Fatalf("expected missing-token protocol error, got %v", err)
				}
			} else if err != nil || finish != test.wantFinish {
				t.Fatalf("finish=%q error=%v, want %q", finish, err, test.wantFinish)
			}
			if calls != test.wantCalls {
				t.Fatalf("upstream calls=%d, want %d", calls, test.wantCalls)
			}
		})
	}
}

func TestMaxOutputTokensCapability(t *testing.T) {
	for _, supported := range []bool{false, true} {
		t.Run(map[bool]string{false: "without-code-64", true: "with-code-64"}[supported], func(t *testing.T) {
			row := make([]json.RawMessage, 7)
			row[6] = json.RawMessage("1024")
			capabilities := map[string]bool{}
			if supported {
				capabilities["capability_code_64"] = true
			}
			defaults, err := decodeGenerationDefaults(row, "model", nil, capabilities, InteractionRouting{})
			if err != nil || defaults.MaxOutputTokens != 1024 || defaults.MaxOutputTokensSupported != supported {
				t.Fatalf("decoded defaults=%+v error=%v", defaults, err)
			}
			for _, test := range []struct {
				name     string
				explicit bool
				max      int64
				want     int64
				invalid  bool
			}{
				{name: "default", want: 1024},
				{name: "explicit", explicit: true, max: 512, want: 512},
				{name: "above-model-limit", explicit: true, max: 2048, want: 1024},
				{name: "zero", explicit: true, invalid: true},
				{name: "negative", explicit: true, max: -1, invalid: true},
			} {
				t.Run(test.name, func(t *testing.T) {
					request := GenerateRequest{Model: "test", Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "hello"}}}}}
					if test.explicit {
						request.Config.MaxOutputTokens = &test.max
					}
					body, _, playgroundErr := EncodeGenerateContentRequest(request, defaults, RequestContext{})
					_, buildBody, buildErr := EncodeBuildGenerateRequest(request, defaults, false, false)
					validationErr := validateGenerateEntry(request, modelEntry{model: Model{ID: "test"}, defaults: defaults})
					if test.invalid {
						if playgroundErr == nil || buildErr == nil || !errors.Is(validationErr, ErrInvalidArgument) {
							t.Fatalf("invalid max accepted: playground=%v build=%v validation=%v", playgroundErr, buildErr, validationErr)
						}
						return
					}
					if playgroundErr != nil || buildErr != nil || validationErr != nil {
						t.Fatalf("valid max rejected: playground=%v build=%v validation=%v", playgroundErr, buildErr, validationErr)
					}
					var wire []any
					if err := json.Unmarshal(body, &wire); err != nil {
						t.Fatal(err)
					}
					var build struct {
						Config map[string]any `json:"generationConfig"`
					}
					if err := json.Unmarshal(buildBody, &build); err != nil {
						t.Fatal(err)
					}
					var want any
					if supported {
						want = float64(test.want)
					}
					value, present := build.Config["maxOutputTokens"]
					if got := valueAt(wire[3].([]any), 3); got != want || value != want || present != supported {
						t.Fatalf("max output tokens: playground=%v build=%v present=%v, want %v supported=%v", got, value, present, want, supported)
					}
				})
			}
		})
	}
}

func TestContinuationGuardRechecksAfterPreparation(t *testing.T) {
	var client *Client
	client = NewClient(ClientOptions{Protected: ProtectedTransportFunc(func(ctx context.Context, _ GenerateRequest, _ RPCRequest) (*RPCResponse, error) {
		client.SetAutoContinuation(false)
		return nil, checkContinuation(ctx)
	})})
	_, err := client.doProtectedParts(t.Context(), GenerateRequest{continuationRound: 1, continuationToken: "next"}, nil, 0, nil, -1, nil)
	if !errors.Is(err, errAutoContinuationDisabled) {
		t.Fatalf("continuation guard did not survive preparation: %v", err)
	}
	ctx := context.WithValue(t.Context(), continuationPolicyContextKey{}, &client.autoContinuationDisabled)
	_, err = (&WorkerProtectedTransport{}).doPrepared(ctx, "", "", "", AccountSelection{}, RPCRequest{})
	if !errors.Is(err, errAutoContinuationDisabled) {
		t.Fatalf("disabled continuation reached the worker: %v", err)
	}
}

func TestContinuationDisablePreservesPriorUsage(t *testing.T) {
	var settled [2]int
	finishRound := func(round int) func(error) {
		return func(err error) {
			if err != nil {
				t.Errorf("round %d settlement: %v", round+1, err)
			}
			settled[round]++
		}
	}
	frame := func(usage []any) []byte {
		candidate := make([]any, 9)
		candidate[1], candidate[8] = 22, "next"
		body, err := json.Marshal([]any{[]any{[]any{[]any{candidate}, nil, usage}}})
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	calls := 0
	var client *Client
	client = NewClient(ClientOptions{Protected: ProtectedTransportFunc(func(context.Context, GenerateRequest, RPCRequest) (*RPCResponse, error) {
		calls++
		if calls > 1 {
			t.Fatal("a third round was sent after disabling continuation")
		}
		reader := &continuationEOFReader{Reader: bytes.NewReader(frame(nil)), atEOF: func() { client.SetAutoContinuation(false) }}
		return &RPCResponse{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {JSONProtobufContentType}}, Body: io.NopCloser(reader), finishCall: finishRound(1)}, nil
	})})
	request := GenerateRequest{Model: "test", Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "hello"}}}}}
	defaults := GenerationDefaults{MaxOutputTokens: officialContinuationStep, MaxOutputTokensSupported: true, ContinuedOutputTokens: 3 * officialContinuationStep}
	var usage *Usage
	finish := ""
	err := client.decodePlaygroundRounds(t.Context(), request, defaults, RequestContext{}, bytes.NewReader(frame([]any{10, 4, 16, nil, nil, nil, nil, 0, nil, 2})), finishRound(0), func(event Event) error {
		if event.Kind == EventUsage {
			usage = event.Usage
		}
		if event.Kind == EventFinish {
			finish = event.FinishReason
		}
		return nil
	}, nil)
	if settled != [2]int{1, 1} {
		t.Fatalf("round settlement counts = %v, want [1 1]", settled)
	}
	if err != nil || calls != 1 || finish != "continuation" || usage == nil || usage.OutputTokens != 4 || usage.ReasoningTokens != 2 || usage.TotalTokens != 16 {
		t.Fatalf("prior usage lost: calls=%d finish=%s usage=%+v error=%v", calls, finish, usage, err)
	}
}

func TestSingleRoundEncodingDropsContinuationToken(t *testing.T) {
	request := GenerateRequest{
		Model: "test", Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "hello"}}}},
		continuationRound: 5, continuationToken: "must-not-be-sent",
	}
	body, proofAt, err := EncodeGenerateContentRequest(request, GenerationDefaults{MaxOutputTokens: officialContinuationStep, MaxOutputTokensSupported: true}, RequestContext{})
	if err != nil {
		t.Fatal(err)
	}
	var wire []any
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire) > 16 && wire[16] != nil {
		t.Fatalf("single-round request leaked continuation token: %s", body)
	}
	if string(body[proofAt:proofAt+len("null")]) != "null" {
		t.Fatal("single-round encoding lost its proof byte location")
	}
}

func TestContinuationAccountSwitchResetsProofAndHonorsPolicy(t *testing.T) {
	for _, disableOnSwitch := range []bool{false, true} {
		t.Run(map[bool]string{false: "continue", true: "disable-on-switch"}[disableOnSwitch], func(t *testing.T) {
			frame := func(finish int, token string) []byte {
				candidate := make([]any, 9)
				candidate[1], candidate[8] = finish, token
				body, err := json.Marshal([]any{[]any{[]any{[]any{candidate}, nil, []any{10, 4, 14}}}})
				if err != nil {
					t.Fatal(err)
				}
				return body
			}
			calls := 0
			client := NewClient(ClientOptions{Protected: ProtectedTransportFunc(func(_ context.Context, request GenerateRequest, _ RPCRequest) (*RPCResponse, error) {
				calls++
				switch calls {
				case 1:
					if request.AccountID != "a" || request.continuationProof != "!a" || request.continuationToken != "next" {
						t.Fatalf("initial continuation lost account or proof: %+v", request)
					}
					return nil, &RPCError{StatusCode: http.StatusTooManyRequests}
				case 2:
					if request.AccountID != "b" || request.continuationProof != "" || request.continuationRound != 1 || request.continuationToken != "next" {
						t.Fatalf("account switch reused another account's proof: %+v", request)
					}
				case 3:
					if request.AccountID != "b" || request.continuationProof != "!b" || request.continuationToken != "last" {
						t.Fatalf("replacement account did not retain its proof: %+v", request)
					}
				default:
					t.Fatal("unexpected extra continuation request")
				}
				body := frame(22, "last")
				if calls == 3 {
					body = frame(1, "")
				}
				return &RPCResponse{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {JSONProtobufContentType}}, Body: io.NopCloser(bytes.NewReader(body)), Proof: "!b"}, nil
			})})
			pool := NewAccountPool([]*Account{{ID: "b", Config: AccountConfig{Enabled: true}, State: AccountReady}}, 1)
			lease, err := pool.AcquireFor(t.Context(), AccountSelection{AccountID: "b"})
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Release()
			switches := 0
			ctx := ContextWithContinuationAccounts(t.Context(), func(ctx context.Context, _ error) (context.Context, error) {
				if disableOnSwitch {
					client.SetAutoContinuation(false)
				}
				return ContextWithAccountLease(ctx, lease), nil
			})
			request := GenerateRequest{Model: "model", AccountID: "a", continuationProof: "!a", Contents: []Content{{Role: RoleUser, Parts: []Part{{Text: "hello"}}}}}
			defaults := GenerationDefaults{MaxOutputTokens: officialContinuationStep, MaxOutputTokensSupported: true, ContinuedOutputTokens: 3 * officialContinuationStep}
			finish := ""
			err = client.decodePlaygroundRounds(ctx, request, defaults, RequestContext{}, bytes.NewReader(frame(22, "next")), (&RPCResponse{}).finish, func(event Event) error {
				if event.Kind == EventFinish {
					finish = event.FinishReason
				}
				return nil
			}, func(_ context.Context, accountID string) {
				switches++
				if accountID != "b" {
					t.Fatalf("switched to unexpected account %q", accountID)
				}
			})
			wantCalls, wantFinish := 3, "stop"
			if disableOnSwitch {
				wantCalls, wantFinish = 1, "continuation"
			}
			if err != nil || calls != wantCalls || finish != wantFinish || switches != 1 {
				t.Fatalf("account switch lost continuation policy: calls=%d finish=%q switches=%d err=%v", calls, finish, switches, err)
			}
		})
	}
}
