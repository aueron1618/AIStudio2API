package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
)

func TestVoiceDesignLifecycle(t *testing.T) {
	const (
		key     = "fixture-voice-key"
		path    = "/v1beta/voices"
		input   = "calm narrator"
		modelID = "fixture-tts"
		payload = `{"voice":{"type":"prompted","model":"models/fixture-tts","display_name":"Narrator","prompted":{"input":"calm narrator"}}}`
	)
	voiceModel := aistudio.Model{ID: modelID, Capabilities: map[string]bool{"speech_metadata": true, "speech_route": true},
		VoiceDetails: []aistudio.VoiceDetail{{Name: "Kore"}}}
	service := &antiTruncationTestService{models: []aistudio.Model{voiceModel}}
	var calls, waits int
	service.generate = func(ctx context.Context, request aistudio.GenerateRequest) (<-chan aistudio.Event, error) {
		calls++
		if aistudio.APIKeyFromContext(ctx) != key {
			t.Fatal("voice generation did not retain the admitted API key")
		}
		finish := aistudio.Event{Kind: aistudio.EventFinish, FinishReason: "STOP"}
		switch request.Model {
		case voicePickModel:
			return testEventStream(aistudio.Event{Kind: aistudio.EventText, Text: `{"voices":["Kore"],"sample":"Hello."}`}, finish), nil
		case modelID:
			part := request.Contents[0].Parts[0]
			if request.Config.SpeechConfig == nil || request.Config.SpeechConfig.VoiceName != "Kore" ||
				part.SpeechMetadata == nil || !strings.HasPrefix(part.SpeechMetadata.Style, input) {
				t.Fatalf("unexpected resolved preview or speech config: %+v", request)
			}
			return testEventStream(aistudio.Event{Kind: aistudio.EventMedia, InlineData: &aistudio.Blob{MIME: "audio/l16;rate=24000", Data: []byte{1, 2, 3, 4}}}, finish), nil
		default:
			t.Fatalf("unexpected model %q", request.Model)
			return nil, nil
		}
	}
	config := Config{APIKey: key, VoicesDir: t.TempDir(), WaitLaunch: func(context.Context) { waits++ }}
	handler := NewHandler(service, config)
	send := func(method, endpoint, body, credential, origin string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, endpoint, strings.NewReader(body))
		r.Header.Set("X-Goog-API-Key", credential)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := send(http.MethodPost, path, payload, "wrong-key", ""); w.Code < 400 || calls != 0 || waits != 0 {
		t.Fatalf("unauthorized creation reached Voice Design: status=%d, calls=%d, waits=%d", w.Code, calls, waits)
	}
	w := send(http.MethodPost, path, payload, key, "https://client.example")
	var created voiceObject
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &created) != nil || calls != 2 || waits != 1 ||
		!storedVoiceID(created.ID) || created.SampleAudio == nil || !bytes.HasPrefix(created.SampleAudio.Data, []byte("RIFF")) {
		t.Fatalf("creation did not return a WAV sample: status=%d, calls=%d, waits=%d, body=%s", w.Code, calls, waits, w.Body)
	}
	speech := `{"model":"fixture-tts","input":"Read this line.","voice":"voices/` + created.ID + `","response_format":"wav"}`
	if w := send(http.MethodPost, "/v1/audio/speech", speech, key, ""); w.Code != http.StatusOK || calls != 3 {
		t.Fatalf("OpenAI Speech did not resolve the persisted voice: status=%d, body=%s", w.Code, w.Body)
	}

	handler = NewHandler(nil, config)
	waits = 0
	voicePath := path + "/" + created.ID
	for _, request := range []struct{ method, path string }{{http.MethodGet, path}, {http.MethodGet, voicePath}, {http.MethodDelete, voicePath}} {
		if w := send(request.method, request.path, "", "wrong-key", ""); w.Code < 400 {
			t.Fatalf("unauthorized %s %s was accepted", request.method, request.path)
		}
	}
	w = send(http.MethodGet, path+"?type=prompted", "", key, "")
	var listed struct{ Voices []voiceObject }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &listed) != nil || len(listed.Voices) != 1 ||
		listed.Voices[0].ID != created.ID || listed.Voices[0].SampleAudio != nil {
		t.Fatalf("unexpected saved voice list: status=%d, body=%s", w.Code, w.Body)
	}
	w = send(http.MethodGet, voicePath, "", key, "")
	var read voiceObject
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &read) != nil || read.SampleAudio == nil ||
		!bytes.Equal(read.SampleAudio.Data, created.SampleAudio.Data) {
		t.Fatalf("saved voice preview changed across restart: status=%d, body=%s", w.Code, w.Body)
	}
	if w := send(http.MethodDelete, voicePath, "", key, ""); w.Code != http.StatusOK {
		t.Fatalf("deletion failed: status=%d, body=%s", w.Code, w.Body)
	}
	if w := send(http.MethodGet, voicePath, "", key, ""); w.Code != http.StatusNotFound || waits != 0 {
		t.Fatalf("voice CRUD depended on the stopped service or did not delete: status=%d, waits=%d", w.Code, waits)
	}
	if files, err := os.ReadDir(config.VoicesDir); err != nil || len(files) != 0 {
		t.Fatalf("deletion left voice files: %v, %v", files, err)
	}
	config.APIKey = ""
	handler = NewHandler(nil, config)
	if w := send(http.MethodGet, path, "", "", "null"); w.Code < 400 {
		t.Fatal("unkeyed Voice Design accepted a null browser origin")
	}
	if w := send(http.MethodGet, path, "", "", "http://localhost:8080"); w.Code != http.StatusOK {
		t.Fatalf("unkeyed loopback browser Voice Design was rejected: status=%d, body=%s", w.Code, w.Body)
	}
}

func TestVoiceRemixBaseFieldPrecedence(t *testing.T) {
	model := aistudio.Model{ID: "fixture-tts", Capabilities: map[string]bool{"speech_metadata": true, "speech_route": true}, VoiceDetails: []aistudio.VoiceDetail{{Name: "Kore"}}}
	service := &antiTruncationTestService{models: []aistudio.Model{model}}
	service.generate = func(context.Context, aistudio.GenerateRequest) (<-chan aistudio.Event, error) {
		t.Fatal("invalid remix base must be rejected before generation")
		return nil, nil
	}
	handler := NewHandler(service, Config{VoicesDir: t.TempDir()})
	for _, tc := range []struct{ name, fields, want string }{
		{"fork", `"base_voice":"old","prompted":{"input":"calm"}`, "old"},
		{"upstream", `"prompted":{"input":"calm","base_voice":"nested"}`, "nested"},
		{"prefer upstream", `"base_voice":"old","prompted":{"input":"calm","base_voice":"nested"}`, "nested"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/v1beta/voices", strings.NewReader(`{"voice":{"type":"prompted","model":"fixture-tts",`+tc.fields+`}}`))
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("invalid base %q: status=%d response=%s", tc.want, w.Code, w.Body)
			}
		})
	}
}

func TestVoiceRankingWaitRespectsCancellation(t *testing.T) {
	model := aistudio.Model{ID: "fixture-tts"}
	ranking := &voiceRanking{ready: make(chan struct{}), voices: []string{"Kore"}}
	defer close(ranking.ready)
	s := &server{voiceRankings: voiceRankings{entries: map[string]*voiceRanking{model.ID + "\nfixture": ranking}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := s.pickVoice(ctx, model, "fixture")
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled ranking waiter returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled waiter remained blocked on another request's ranking")
	}
}
