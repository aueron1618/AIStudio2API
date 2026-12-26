package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
	"github.com/Mag1cFall/AIStudio2API/internal/camoufoxnative"
)

type generationTestService struct {
	aistudio.Service
	generate func(context.Context, aistudio.GenerateRequest) (<-chan aistudio.Event, error)
}

func (s generationTestService) Models(ctx context.Context) ([]aistudio.Model, error) {
	if s.Service != nil {
		return s.Service.Models(ctx)
	}
	return nil, nil
}

func (s generationTestService) Generate(ctx context.Context, request aistudio.GenerateRequest) (<-chan aistudio.Event, error) {
	return s.generate(ctx, request)
}

func testEventStream(events ...aistudio.Event) <-chan aistudio.Event {
	stream := make(chan aistudio.Event, len(events))
	for _, event := range events {
		stream <- event
	}
	close(stream)
	return stream
}

type responseStateCapture struct {
	saved      []SavedState
	unreadable string
}

func (capture *responseStateCapture) Index() []StateNode {
	index := make([]StateNode, 0, len(capture.saved))
	for _, saved := range capture.saved {
		index = append(index, StateNode{ID: saved.ID, ParentID: saved.ParentID})
	}
	return index
}

func (capture *responseStateCapture) Read(id string) ([]byte, bool) {
	if id == capture.unreadable {
		return nil, false
	}
	for _, saved := range capture.saved {
		if saved.ID == id {
			return saved.Data, true
		}
	}
	return nil, false
}

func (capture *responseStateCapture) Save(saved []SavedState, removed []string, done func(error)) {
	for _, state := range saved {
		index := slices.IndexFunc(capture.saved, func(old SavedState) bool { return old.ID == state.ID })
		if index < 0 {
			capture.saved = append(capture.saved, state)
		} else {
			capture.saved[index] = state
		}
	}
	capture.saved = slices.DeleteFunc(capture.saved, func(state SavedState) bool { return slices.Contains(removed, state.ID) })
	go done(nil)
}

func TestLegacyStatePayloadMigration(t *testing.T) {
	const root = `{
		"ParentID":"","Contents":[{"role":"user","parts":[
			{"text":"old question"},
			{"inline_data":{"mime":"audio/pcm","data":"AQI="}},
			{"file":{"id":"legacy-file","name":"fixture.png","mime":"image/png"}},
			{"function_call":{"id":"legacy-call","name":"lookup","arguments":{"query":"before"},"thought_signature":"legacy-signature"}},
			{"function_result":{"id":"legacy-call","name":"lookup","content":{"answer":1}}}
		]}],"InlineInstructions":["old instruction"],"LegacyExtra":{"preserve":true},`
	const child = `{"ParentID":"legacy-parent","Contents":[{"role":"assistant","parts":[{"text":"new answer","thought_signature":"answer-signature"}]}],"InlineInstructions":["new instruction"],`
	for _, test := range []struct {
		kind, parent, current string
		interaction           bool
	}{
		{"response", `"Record":{"Model":"old-model","Shell":{"id":"legacy-parent","status":"completed","model":"old-response-model"},"Input":[{"ID":"input-parent","Raw":{"id":"input-parent","type":"message","role":"user","content":"old question"}}],"Output":[{"ID":"output-parent","Raw":{"id":"output-parent","type":"reasoning","encrypted_content":"legacy-signature","summary":[]}}]},"Interaction":null}`,
			`"Record":{"Model":"new-model","Shell":{"id":"legacy-child","status":"completed","model":"new-response-model"},"Input":[{"ID":"input-child","Raw":{"id":"input-child","type":"message","role":"user","content":"next"}}],"Output":[],"Include":["reasoning.encrypted_content"]},"Interaction":null}`, false},
		{"interaction", `"Record":null,"Interaction":{"object":{"id":"legacy-parent","status":"completed","model":"old-agent"},"input":[{"type":"user_input","content":[{"type":"text","text":"old question"}]}],"upstream":"old-upstream-id","account":"fixture-account","agent":"old-agent"}}`,
			`"Record":null,"Interaction":{"object":{"id":"legacy-child","status":"completed","model":"new-agent"},"input":[{"type":"user_input","content":[{"type":"text","text":"next"}]}],"upstream":"new-upstream-id","account":"fixture-account","agent":"new-agent"}}`, true},
		{"audio", `"Record":null,"Interaction":null}`, `"Record":null,"Interaction":null}`, false},
	} {
		t.Run(test.kind, func(t *testing.T) {
			capture := &responseStateCapture{}
			for _, fixture := range []struct{ id, payload string }{{"legacy-parent", root + test.parent}, {"legacy-child", child + test.current}} {
				data := []byte(fixture.payload)
				saved, err := MigrateLegacySavedState(fixture.id, data)
				if err != nil || saved.ID != fixture.id || !bytes.Equal(saved.Data, data) {
					t.Fatalf("legacy payload changed: %+v, %v", saved, err)
				}
				capture.saved = append(capture.saved, saved)
			}
			store := newResponseStateStore(capture)
			if store.parents["legacy-child"] != "legacy-parent" || len(store.states) != 0 {
				t.Fatal("legacy link was lost or lazy loading was bypassed")
			}
			history, ok := store.Load("legacy-child")
			if !ok || history.ID != "legacy-child" || len(history.Contents) != 2 || !reflect.DeepEqual(history.InlineInstructions, []string{"old instruction", "new instruction"}) {
				t.Fatalf("legacy continuation was not restored: %+v", history)
			}
			parts := history.Contents[0].Parts
			if parts[0].Text != "old question" || parts[1].InlineData.MIME != "audio/pcm" || !bytes.Equal(parts[1].InlineData.Data, []byte{1, 2}) || parts[2].File.ID != "legacy-file" || parts[3].FunctionCall.ThoughtSignature != "legacy-signature" || string(parts[4].FunctionResult.Content) != `{"answer":1}` {
				t.Fatalf("legacy media, tool identity or signature changed: %+v", parts)
			}
			if test.interaction {
				record, exists := store.Interaction("legacy-child")
				if !exists || !history.Interaction || history.Upstream != "new-upstream-id" || history.AccountID != "fixture-account" || history.Agent != "new-agent" || record.stream != nil || len(record.input) != 1 {
					t.Fatal("legacy interaction lost its account binding, ID or input")
				}
			} else if test.kind == "response" {
				response, _, exists := store.Response("legacy-child", nil)
				if !exists || history.Model != "new-model" || !bytes.Contains(response, []byte(`"model":"new-response-model"`)) {
					t.Fatal("legacy response model or response ID was lost")
				}
				items, exists := store.InputItems("legacy-child")
				if !exists || len(items) != 3 || items[0].ID != "input-parent" || items[1].ID != "output-parent" || items[2].ID != "input-child" {
					t.Fatal("legacy input/output item IDs were not restored")
				}
			}
			if !store.Delete("legacy-parent", test.interaction) {
				t.Fatal("legacy parent could not be removed")
			}
			restored := newResponseStateStore(capture)
			after, ok := restored.Load("legacy-child")
			if !ok || !reflect.DeepEqual(history, after) {
				t.Fatalf("removing and reopening the parent lost continuation: before=%+v after=%+v", history, after)
			}
			restored.Store("continued-id", after, generationResult{}, responseState{Contents: []aistudio.Content{{Role: aistudio.RoleUser, Parts: []aistudio.Part{{Text: "continue"}}}}})
			continued, ok := restored.Load("continued-id")
			if !ok || continued.ID != "continued-id" || len(continued.Contents) != 3 {
				t.Fatal("migrated continuation ID could not be reused")
			}
		})
	}
	for _, data := range []string{"", "null", "[]", `{"ParentID":3}`, `{"ParentID":"parent"} {}`} {
		if _, err := MigrateLegacySavedState("invalid", []byte(data)); err == nil {
			t.Fatalf("invalid legacy payload was accepted: %s", data)
		}
	}
}

func TestStateDeleteDoesNotLoseUnreadableChild(t *testing.T) {
	parent, err := MigrateLegacySavedState("parent", []byte(`{"ParentID":"","Contents":[{"role":"user","parts":[{"text":"old"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	child, err := MigrateLegacySavedState("child", []byte(`{"ParentID":"parent","Contents":[{"role":"user","parts":[{"text":"new"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	capture := &responseStateCapture{saved: []SavedState{parent, child}, unreadable: "child"}
	store := newResponseStateStore(capture)
	if store.Delete("parent", false) || len(capture.saved) != 2 || store.parents["child"] != "parent" {
		t.Fatal("failed lazy read deleted persistent history")
	}
	capture.unreadable = ""
	if !store.Delete("parent", false) {
		t.Fatal("recovered lazy read could not remove parent")
	}
	history, ok := newResponseStateStore(capture).Load("child")
	if !ok || len(history.Contents) != 2 {
		t.Fatal("retried removal lost history")
	}
}

func TestResponseStatePersistenceBoundaries(t *testing.T) {
	for _, kind := range []string{"response", "interaction"} {
		for _, status := range []string{"queued", "in_progress", "completed", "failed", "cancelled"} {
			t.Run(kind+"/"+status, func(t *testing.T) {
				capture := &responseStateCapture{}
				store := newResponseStateStore(capture)
				object := json.RawMessage(fmt.Sprintf(`{"id":"node","status":%q}`, status))
				input := json.RawMessage(`{"type":"text","text":"question"}`)
				lazy := aistudio.NewLazyBlob("image/png", []byte("AQI="))
				state := responseState{Contents: []aistudio.Content{{Role: aistudio.RoleUser, Parts: []aistudio.Part{{Text: "question"}, {InlineData: lazy}}}}}
				if kind == "response" {
					state.Record = &responseRecord{Model: "model", Shell: object, Background: true, Stream: &streamLog{}}
				} else {
					state.Interaction = &interactionRecord{object: object, input: []json.RawMessage{input}, upstream: "upstream-operation", account: "fixture-account", agent: "agent-model", stream: &streamLog{}}
				}
				store.Store("node", responseHistory{}, generationResult{}, state)
				if status == "queued" || status == "in_progress" {
					if len(capture.saved) != 0 {
						t.Fatal("in-flight task was persisted as restartable")
					}
					return
				}
				if len(capture.saved) != 1 {
					t.Fatal("terminal continuation node was not persisted")
				}
				restored := newResponseStateStore(capture)
				history, ok := restored.Load("node")
				if !ok || len(history.Contents) != 1 || history.Contents[0].Parts[0].Text != "question" {
					t.Fatal("restart lost continuation contents")
				}
				parts := history.Contents[0].Parts
				if len(parts) != 2 || parts[1].InlineData == nil || parts[1].InlineData.MIME != "image/png" ||
					!bytes.Equal(parts[1].InlineData.Bytes(), []byte{1, 2}) || len(lazy.Data) != 0 {
					t.Fatal("persisting a lazy attachment changed the live blob or lost restored data")
				}
				if kind == "response" {
					if history.Model != "model" {
						t.Fatal("restart lost the response model")
					}
					if _, exists := restored.Stream("node"); exists {
						t.Fatal("restart restored a live SSE stream")
					}
				} else {
					if !history.Interaction || history.Upstream != "upstream-operation" || history.AccountID != "fixture-account" || history.Agent != "agent-model" {
						t.Fatal("restart lost the agent continuation's account binding")
					}
					record, exists := restored.Interaction("node")
					if !exists || record.stream != nil || len(record.input) != 1 || !bytes.Equal(record.input[0], input) || !bytes.Equal(record.object, object) {
						t.Fatal("restart changed the interaction object or restored a live stream")
					}
				}
			})
		}
	}
}

func TestResponsesPersistsRewrittenMCPApprovalInput(t *testing.T) {
	s := &server{responseStates: newResponseStateStore(nil)}
	request := responsesRequest{Model: "test", Input: json.RawMessage(`[
		{"type":"mcp_approval_request","id":"mcpr_call","server_label":"fixture","name":"lookup","arguments":"{}"},
		{"type":"mcp_approval_response","approval_request_id":"mcpr_call","approve":false,"reason":"not allowed"}
	]`)}
	prepared, err := s.prepareResponses(t.Context(), &request, "response", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.input) != 2 || responsesItemType(prepared.input[0].Raw) != "function_call" || responsesItemType(prepared.input[1].Raw) != "function_call_output" {
		t.Fatalf("saved input did not follow the rewritten generation history: %+v", prepared.input)
	}
	if !bytes.Contains(prepared.input[1].Raw, []byte("not allowed")) {
		t.Fatal("saved input dropped the approval result")
	}
}

func newProtocolTestServer(t *testing.T, service aistudio.Service) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(NewHandler(service, Config{}))
	s.Client().Timeout = 5 * time.Second
	t.Cleanup(s.Close)
	return s
}

func protocolTestRequest(t *testing.T, s *httptest.Server, method, path, body string, headers http.Header) (*http.Response, []byte) {
	t.Helper()
	r, err := http.NewRequest(method, s.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	for name, values := range headers {
		r.Header[name] = values
	}
	response, err := s.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, raw
}

func sseTestPayloads(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	var frames []map[string]any
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			continue
		}
		var frame map[string]any
		if err := json.Unmarshal([]byte(data), &frame); err != nil {
			t.Fatalf("invalid SSE data %q: %v", data, err)
		}
		frames = append(frames, frame)
	}
	if len(frames) == 0 {
		t.Fatalf("no SSE frames: %s", raw)
	}
	return frames
}

type sseMarshalFunc func() ([]byte, error)

func (marshal sseMarshalFunc) MarshalJSON() ([]byte, error) { return marshal() }

func TestResponsesHeartbeatSequence(t *testing.T) {
	for _, terminal := range []string{"completed", "incomplete", "failed"} {
		t.Run(terminal, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			stream, err := openStream(recorder, sseHeartbeat)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.stop()
			request := responsesRequest{
				Model: "test-model", Instructions: "private-instructions", Input: json.RawMessage(`"private-input"`),
				Metadata: map[string]string{"secret": "private-metadata"}, PreviousResponseID: "private-previous",
				Tools: []responsesTool{{Type: "function", Name: "private-function"}},
			}
			writer := newResponsesWriter(stream, "resp-test", 123, request)
			for _, event := range []string{"response.created", "response.in_progress"} {
				if err := writer.emit(event, map[string]any{"response": responseShell(writer.id, writer.created, "in_progress", request)}); err != nil {
					t.Fatal(err)
				}
			}
			stream.setFrame(writer.progressFrame)

			encoding, resume := make(chan struct{}), make(chan struct{})
			emitted, beaten := make(chan error, 1), make(chan struct{})
			go func() {
				emitted <- writer.emit("response.output_text.delta", map[string]any{"delta": sseMarshalFunc(func() ([]byte, error) {
					close(encoding)
					<-resume
					return []byte(`"first"`), nil
				})})
			}()
			<-encoding
			// Pause after taking the event's number. A free lock lets the heartbeat
			// overtake it deterministically, reproducing the original wire order.
			if stream.mu.TryLock() {
				stream.mu.Unlock()
				stream.beat()
				close(beaten)
			} else {
				go func() {
					stream.beat()
					close(beaten)
				}()
			}
			close(resume)
			if err := <-emitted; err != nil {
				t.Error(err)
			}
			<-beaten

			const rounds = 64
			var concurrent sync.WaitGroup
			start := make(chan struct{})
			for range 2 {
				concurrent.Go(func() {
					<-start
					for range rounds {
						if err := writer.emit("response.output_text.delta", map[string]any{"delta": "next"}); err != nil {
							t.Error(err)
							return
						}
					}
				})
			}
			concurrent.Go(func() {
				<-start
				for range rounds {
					stream.beat()
				}
			})
			close(start)
			concurrent.Wait()
			if terminal == "failed" {
				err = writer.failed(io.ErrUnexpectedEOF)
			} else {
				err = writer.terminal(responseShell(writer.id, writer.created, terminal, request))
			}
			if err != nil {
				t.Fatal(err)
			}
			stream.stop()
			stream.beat()

			frames := sseTestPayloads(t, recorder.Body.Bytes())
			if len(frames) != 5+3*rounds {
				t.Fatalf("got %d frames, want %d", len(frames), 5+3*rounds)
			}
			for index, frame := range frames {
				if frame["sequence_number"] != float64(index) {
					t.Fatalf("wire frame %d has sequence_number=%v", index, frame["sequence_number"])
				}
				if index > 1 && frame["type"] == "response.in_progress" {
					raw, _ := json.Marshal(frame)
					if bytes.Contains(raw, []byte("private-")) {
						t.Fatalf("heartbeat echoed request fields: %s", raw)
					}
					shell := frame["response"].(map[string]any)
					if shell["id"] != writer.id || shell["model"] != request.Model || shell["status"] != "in_progress" {
						t.Fatalf("heartbeat lost response identity: %s", raw)
					}
				}
			}
			last := frames[len(frames)-1]
			if last["type"] != "response."+terminal || last["response"].(map[string]any)["status"] != terminal {
				t.Fatalf("terminal event was lost: %+v", last)
			}
		})
	}
}

func TestStreamHeartbeatFormats(t *testing.T) {
	for _, frame := range []string{sseHeartbeat, anthropicHeartbeat, geminiHeartbeat} {
		t.Run(fmt.Sprintf("frame=%q", frame), func(t *testing.T) {
			recorder := httptest.NewRecorder()
			stream, err := openStream(recorder, frame)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.stop()
			stream.beat()
			if _, err := stream.Write([]byte("payload")); err != nil {
				t.Fatal(err)
			}
			if err := stream.FlushError(); err != nil {
				t.Fatal(err)
			}
			stream.beat()
			stream.stop()
			stream.beat()
			if got := recorder.Body.String(); got != frame+"payload"+frame {
				t.Fatalf("heartbeat framing changed: %q", got)
			}
		})
	}
}

type protocolFixtureTransport struct {
	catalog, output []byte
	requests        chan aistudio.GenerateRequest
}

func (transport *protocolFixtureTransport) PageCatalog(context.Context, string, bool) (camoufoxnative.PageCatalog, error) {
	return camoufoxnative.PageCatalog{Logging: []byte(`[]`), Tier: []byte(`[]`), Models: transport.catalog}, nil
}

func (transport *protocolFixtureTransport) Do(_ context.Context, request aistudio.RPCRequest) (*aistudio.RPCResponse, error) {
	if request.Method != "ListModels" {
		return nil, fmt.Errorf("unexpected RPC %s", request.Method)
	}
	return &aistudio.RPCResponse{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {aistudio.JSONProtobufContentType}}, Body: io.NopCloser(bytes.NewReader(transport.catalog))}, nil
}

func (transport *protocolFixtureTransport) DoProtected(_ context.Context, request aistudio.GenerateRequest, _ aistudio.RPCRequest) (*aistudio.RPCResponse, error) {
	transport.requests <- request
	return &aistudio.RPCResponse{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {aistudio.JSONProtobufContentType}}, Body: io.NopCloser(bytes.NewReader(transport.output))}, nil
}

func TestExplicitThinkingOutput(t *testing.T) {
	// Exercise the real client filter, rather than imitating HideThinking in a service fake.
	row := make([]any, 65)
	row[0], row[3], row[5], row[6] = "models/test", "Test", 32768, 4096
	row[7], row[64] = []string{"generateContent"}, []int{1, 10, 25, 35}
	catalog, err := json.Marshal([]any{[]any{row}})
	if err != nil {
		t.Fatal(err)
	}
	thought, call := make([]any, 15), make([]any, 15)
	thought[1], thought[12], thought[14] = "private-thought", true, "fixture-signature"
	call[10], call[14] = []any{"lookup", nil, "call_sig"}, "fixture-signature"
	content := []any{[]any{thought, call, []any{nil, "answer"}}, "model"}
	frame := []any{[]any{[]any{content, 1}}, nil, []any{10, 2, 15, nil, nil, nil, nil, 0, nil, 3}}
	output, err := json.Marshal([]any{[]any{frame}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		protocol, name, config string
		hidden                 bool
	}{
		{"gemini", "default", "", true},
		{"gemini", "level_only", `,"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}`, true},
		{"gemini", "false", `,"generationConfig":{"thinkingConfig":{"includeThoughts":false}}`, true},
		{"gemini", "true", `,"generationConfig":{"thinkingConfig":{"includeThoughts":true}}`, false},
		{"gemini", "snake_case", `,"generation_config":{"thinking_config":{"include_thoughts":true}}`, false},
		{"anthropic", "default", "", true},
		{"anthropic", "disabled", `,"thinking":{"type":"disabled"}`, true},
		{"anthropic", "enabled", `,"thinking":{"type":"enabled","budget_tokens":1024}`, false},
		{"anthropic", "adaptive", `,"thinking":{"type":"adaptive"}`, false},
		{"responses", "default", "", true},
		{"responses", "effort_only", `,"reasoning":{"effort":"high"}`, true},
		{"responses", "none", `,"reasoning":{"summary":"none"}`, true},
		{"responses", "auto", `,"reasoning":{"summary":"auto"}`, false},
		{"responses", "concise", `,"reasoning":{"summary":"concise"}`, false},
		{"responses", "detailed", `,"reasoning":{"summary":"detailed"}`, false},
		{"responses", "legacy_summary", `,"reasoning":{"generate_summary":"auto"}`, false},
		{"responses", "summary_precedence", `,"reasoning":{"summary":"none","generate_summary":"auto"}`, true},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%s/stream=%t", tc.protocol, tc.name, stream), func(t *testing.T) {
				transport := &protocolFixtureTransport{catalog: catalog, output: output, requests: make(chan aistudio.GenerateRequest, 1)}
				client := aistudio.NewClient(aistudio.ClientOptions{Transport: transport, Protected: transport, Pages: transport})
				path, body, usage := "", "", ""
				switch tc.protocol {
				case "gemini":
					path = "/v1beta/models/test:generateContent"
					if stream {
						path = "/v1beta/models/test:streamGenerateContent?alt=sse"
					}
					body = `{"contents":[{"parts":[{"text":"hi"}]}],"tools":[{"functionDeclarations":[{"name":"lookup"}]}]` + tc.config + `}`
					usage = `"thoughtsTokenCount":3`
				case "anthropic":
					path = "/v1/messages"
					body = `{"model":"test","max_tokens":2048,"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"lookup"}]` + tc.config + fmt.Sprintf(`,"stream":%t}`, stream)
					usage = `"output_tokens":5`
				case "responses":
					path = "/v1/responses"
					// Responses returns replayable signatures through its standard opt-in field.
					body = `{"model":"test","input":"hi","include":["reasoning.encrypted_content"],"tools":[{"type":"function","name":"lookup"}]` + tc.config + fmt.Sprintf(`,"stream":%t}`, stream)
					usage = `"reasoning_tokens":3`
				}
				response, raw := protocolTestRequest(t, newProtocolTestServer(t, generationTestService{generate: client.Generate}), http.MethodPost, path, body, nil)
				if response.StatusCode != http.StatusOK {
					t.Fatalf("status=%d: %s", response.StatusCode, raw)
				}
				select {
				case request := <-transport.requests:
					if request.Config.HideThinking != tc.hidden {
						t.Errorf("HideThinking=%t, want %t", request.Config.HideThinking, tc.hidden)
					}
				default:
					t.Fatal("no GenerateContent request")
				}
				if bytes.Contains(raw, []byte("private-thought")) == tc.hidden {
					t.Errorf("hidden=%t: %s", tc.hidden, raw)
				}
				if !bytes.Contains(raw, []byte("fixture-signature")) || !bytes.Contains(raw, []byte(usage)) {
					t.Errorf("signature or thinking usage lost: %s", raw)
				}
				if stream {
					_ = sseTestPayloads(t, raw)
				}
			})
		}
	}
}

func TestChatLegacyFunctions(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			requests := make(chan aistudio.GenerateRequest, 1)
			call := aistudio.FunctionCall{ID: "call_new", Name: "lookup", Arguments: json.RawMessage(`{"query":"now"}`)}
			service := generationTestService{generate: func(_ context.Context, request aistudio.GenerateRequest) (<-chan aistudio.Event, error) {
				requests <- request
				return testEventStream(aistudio.Event{Kind: aistudio.EventToolCall, FunctionCall: &call}, aistudio.Event{Kind: aistudio.EventFinish, FinishReason: "other"}), nil
			}}
			body := `{"model":"test","functions":[{"name":"lookup","parameters":{"type":"object","properties":{"query":{"type":"string"}}}}],"function_call":{"name":"lookup"},"parallel_tool_calls":true,"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":null,"function_call":{"name":"lookup","arguments":"{\"query\":\"before\"}"}},{"role":"function","name":"lookup","content":"old result"}]` + fmt.Sprintf(`,"stream":%t}`, stream)
			response, raw := protocolTestRequest(t, newProtocolTestServer(t, service), http.MethodPost, "/v1/chat/completions", body, nil)
			if response.StatusCode != http.StatusOK {
				t.Fatalf("status=%d: %s", response.StatusCode, raw)
			}
			request := <-requests
			config := request.Tools.ToolConfig
			if len(request.Tools.Functions) != 1 || request.Tools.Functions[0].Name != "lookup" || config.Mode != "required" || !reflect.DeepEqual(config.AllowedFunctionNames, []string{"lookup"}) || config.ParallelCalls == nil || *config.ParallelCalls {
				t.Fatalf("legacy tool config=%+v", request.Tools)
			}
			if len(request.Contents) != 3 || request.Contents[1].Role != aistudio.RoleAssistant || request.Contents[2].Role != aistudio.RoleTool {
				t.Fatalf("legacy history=%+v", request.Contents)
			}
			historyCall, historyResult := request.Contents[1].Parts[0].FunctionCall, request.Contents[2].Parts[0].FunctionResult
			if historyCall == nil || historyCall.Name != "lookup" || string(historyCall.Arguments) != `{"query":"before"}` || historyResult == nil || historyResult.Name != "lookup" || string(historyResult.Content) != `{"result":"old result"}` {
				t.Fatalf("call=%+v result=%+v", historyCall, historyResult)
			}
			if _, _, err := aistudio.EncodeGenerateContentRequest(request, aistudio.GenerationDefaults{MaxOutputTokens: 1024}, aistudio.RequestContext{}); err != nil {
				t.Fatalf("legacy history cannot be encoded: %v", err)
			}
			var frames []map[string]any
			if stream {
				frames = sseTestPayloads(t, raw)
				if strings.Count(string(raw), "data: [DONE]") != 1 {
					t.Fatalf("missing stream terminator: %s", raw)
				}
			} else {
				var frame map[string]any
				if err := json.Unmarshal(raw, &frame); err != nil {
					t.Fatal(err)
				}
				frames = []map[string]any{frame}
			}
			calls, finishes := 0, 0
			for _, frame := range frames {
				choice := frame["choices"].([]any)[0].(map[string]any)
				key := "message"
				if stream {
					key = "delta"
				}
				message := choice[key].(map[string]any)
				if message["tool_calls"] != nil {
					t.Errorf("legacy request returned tool_calls: %s", raw)
				}
				if output, ok := message["function_call"].(map[string]any); ok {
					calls++
					if !reflect.DeepEqual(output, map[string]any{"name": call.Name, "arguments": string(call.Arguments)}) {
						t.Errorf("legacy call=%+v", output)
					}
				}
				if choice["finish_reason"] == "function_call" {
					finishes++
				}
			}
			if calls != 1 || finishes != 1 {
				t.Fatalf("calls=%d finishes=%d: %s", calls, finishes, raw)
			}
		})
	}
	for _, tc := range []struct{ choice, modern, mode string }{
		{`"auto"`, "", "auto"}, {`"none"`, "", "none"}, {`{"name":"lookup"}`, `"none"`, "none"},
	} {
		request := chatRequest{Functions: []json.RawMessage{json.RawMessage(`{"name":"lookup"}`)}, FunctionCall: json.RawMessage(tc.choice), ToolChoice: json.RawMessage(tc.modern)}
		if err := request.mergeLegacyFunctions(); err != nil {
			t.Fatal(err)
		}
		generated, err := request.toGenerateRequest("test")
		if err != nil || generated.Tools.ToolConfig.Mode != tc.mode {
			t.Errorf("choice=%s modern=%s config=%+v err=%v", tc.choice, tc.modern, generated.Tools.ToolConfig, err)
		}
	}
	request := chatRequest{Functions: []json.RawMessage{json.RawMessage(`42`)}}
	if request.mergeLegacyFunctions() == nil {
		t.Error("invalid legacy declaration accepted")
	}
}

func TestContentPolicyErrorsHTTP(t *testing.T) {
	row := make([]any, 8)
	row[0], row[3], row[5], row[6], row[7] = "models/test", "Test", 32768, 4096, []string{"generateContent"}
	catalog, err := json.Marshal([]any{[]any{row}})
	if err != nil {
		t.Fatal(err)
	}
	for _, protocol := range []string{"chat", "anthropic", "responses", "gemini"} {
		for _, test := range []struct {
			name            string
			stream, partial bool
		}{
			{name: "unary"},
			{name: "stream-before-output", stream: true},
			{name: "stream-after-output", stream: true, partial: true},
		} {
			t.Run(protocol+"/"+test.name, func(t *testing.T) {
				var frames []any
				if test.partial {
					content := []any{[]any{[]any{nil, "partial-answer"}}, "model"}
					frames = append(frames, []any{[]any{[]any{content, nil}}})
				}
				var usage any
				if !test.stream || test.partial {
					usage = []any{10, 4, 14}
				}
				frames = append(frames, []any{[]any{[]any{[]any{[]any{}, "model"}, 3}}, nil, usage})
				output, err := json.Marshal([]any{frames})
				if err != nil {
					t.Fatal(err)
				}
				transport := &protocolFixtureTransport{catalog: catalog, output: output, requests: make(chan aistudio.GenerateRequest, 1)}
				client := aistudio.NewClient(aistudio.ClientOptions{Transport: transport, Protected: transport, Pages: transport})
				var path, body string
				switch protocol {
				case "chat":
					path, body = "/v1/chat/completions", fmt.Sprintf(`{"model":"test","messages":[{"role":"user","content":"hi"}],"stream":%t}`, test.stream)
				case "anthropic":
					path, body = "/v1/messages", fmt.Sprintf(`{"model":"test","max_tokens":1024,"messages":[{"role":"user","content":"hi"}],"stream":%t}`, test.stream)
				case "responses":
					path, body = "/v1/responses", fmt.Sprintf(`{"model":"test","input":"hi","stream":%t}`, test.stream)
				case "gemini":
					path, body = "/v1beta/models/test:generateContent", `{"contents":[{"parts":[{"text":"hi"}]}]}`
					if test.stream {
						path = "/v1beta/models/test:streamGenerateContent?alt=sse"
					}
				}
				response, raw := protocolTestRequest(t, newProtocolTestServer(t, generationTestService{generate: client.Generate}), http.MethodPost, path, body, nil)
				wantStatus := http.StatusBadGateway
				if test.partial {
					wantStatus = http.StatusOK
					if !bytes.Contains(raw, []byte("partial-answer")) {
						t.Fatalf("stream lost its earlier output: %s", raw)
					}
					_ = sseTestPayloads(t, raw)
				}
				if response.StatusCode != wantStatus || !bytes.Contains(raw, []byte(`"error"`)) || !bytes.Contains(raw, []byte("SAFETY")) {
					t.Fatalf("policy failure status=%d want=%d: %s", response.StatusCode, wantStatus, raw)
				}
			})
		}
	}
}

func TestProtocolFinishReasons(t *testing.T) {
	// Content-policy reasons arrive as errors, while provider-specific reasons
	// retain their refusal mapping. Malformed responses are not safety refusals.
	for _, tc := range []struct {
		reasons, chat, anthropic, incomplete string
	}{
		{"stop,unspecified,other,language,malformed_function_call,unexpected_tool_call,too_many_tool_calls,image_other,no_image,missing_thought_signature,malformed_response,unrecognized_name,pause_turn", "stop", "end_turn", ""},
		{"provider_42", "content_filter", "refusal", "content_filter"},
		{"max_tokens,continuation", "length", "max_tokens", "max_output_tokens"},
		{"stop_sequence", "stop", "stop_sequence", ""},
	} {
		for _, reason := range strings.Split(tc.reasons, ",") {
			for _, hasTools := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/tools=%t", reason, hasTools), func(t *testing.T) {
					result := generationResult{finishReason: reason, stopSequence: "END"}
					if hasTools {
						result.toolCalls = []aistudio.FunctionCall{{ID: "call", Name: "lookup", Arguments: json.RawMessage(`{}`)}}
					}
					chat, anthropic := tc.chat, tc.anthropic
					if hasTools && chat == "stop" && reason != "stop_sequence" {
						chat = "tool_calls"
					}
					if hasTools && anthropic == "end_turn" {
						anthropic = "tool_use"
					}
					if got := chatCompletionChoice(0, result, nil, mediaOutput{})["finish_reason"]; got != chat {
						t.Errorf("chat=%v want=%s", got, chat)
					}
					message := buildAnthropicResponse("test", "test", result, anthropicSearchCipher(""), false, mediaOutput{}, nil)
					if message["stop_reason"] != anthropic {
						t.Errorf("anthropic=%v want=%s", message["stop_reason"], anthropic)
					}
					if reason == "stop_sequence" {
						sequence, ok := message["stop_sequence"].(*string)
						if !ok || sequence == nil || *sequence != "END" {
							t.Error("stop sequence was lost")
						}
					}
					response, err := buildResponsesObjectWithContext(t.Context(), "test", 0, responsesRequest{}, result, nil)
					if err != nil {
						t.Fatal(err)
					}
					if tc.incomplete == "" {
						if response["status"] != "completed" || response["incomplete_details"] != nil {
							t.Errorf("normal finish marked incomplete: %+v", response)
						}
					} else if response["status"] != "incomplete" || !reflect.DeepEqual(response["incomplete_details"], map[string]any{"reason": tc.incomplete}) {
						t.Errorf("incomplete finish=%+v", response)
					}
					if reason == "provider_42" && (response["provider_finish_reason"] != reason || message["provider_finish_reason"] != reason) {
						t.Error("provider finish reason lost")
					}
				})
			}
		}
	}
}
