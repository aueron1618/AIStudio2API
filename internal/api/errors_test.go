package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
)

func TestRetryAfterRounding(t *testing.T) {
	for _, tc := range []struct {
		delay time.Duration
		want  string
	}{
		{-time.Second, ""}, {0, ""}, {time.Nanosecond, "1"}, {time.Second, "1"},
		{time.Second + time.Nanosecond, "2"}, {1500 * time.Millisecond, "2"},
	} {
		w := httptest.NewRecorder()
		err := fmt.Errorf("wrapped: %w", &aistudio.RPCError{StatusCode: 429, RetryDelay: tc.delay})
		seconds := setRetryAfter(w, err)
		if got := w.Header().Get("Retry-After"); got != tc.want || (seconds == 0) != (tc.want == "") {
			t.Errorf("delay=%s seconds=%d header=%q want=%q", tc.delay, seconds, got, tc.want)
		}
	}
	for _, err := range []error{errors.New("no retry hint"), &aistudio.AllCoolingError{}, &aistudio.AllCoolingError{Until: time.Now().Add(-time.Hour)}} {
		w := httptest.NewRecorder()
		if setRetryAfter(w, err) != 0 || w.Header().Get("Retry-After") != "" {
			t.Errorf("unexpected retry hint for %v", err)
		}
	}
	until := time.Now().Add(time.Hour + 1500*time.Millisecond)
	w := httptest.NewRecorder()
	before := time.Now()
	seconds := setRetryAfter(w, fmt.Errorf("wrapped: %w", &aistudio.AllCoolingError{Until: until}))
	after := time.Now()
	minSeconds, maxSeconds := int64(math.Ceil(until.Sub(after).Seconds())), int64(math.Ceil(until.Sub(before).Seconds()))
	if seconds < minSeconds || seconds > maxSeconds || w.Header().Get("Retry-After") != strconv.FormatInt(seconds, 10) {
		t.Fatalf("AllCoolingError seconds=%d, want %d..%d; headers=%v", seconds, minSeconds, maxSeconds, w.Header())
	}
}

func TestRequestErrorPayloads(t *testing.T) {
	err := &aistudio.RPCError{StatusCode: 429, RetryDelay: 1500 * time.Millisecond, Message: "rate limited"}
	for _, tc := range []struct {
		name  string
		write func(http.ResponseWriter, error)
		want  map[string]any
	}{
		{"openai", writeOpenAIRequestError, map[string]any{"error": map[string]any{"message": "rate limited. Please try again in 2s.", "type": "requests", "code": "rate_limit_exceeded", "param": nil}}},
		{"anthropic", writeAnthropicRequestError, map[string]any{"type": "error", "error": map[string]any{"type": "rate_limit_error", "message": "rate limited. Please try again in 2s."}}},
		{"gemini", writeGeminiRequestError, map[string]any{"error": map[string]any{"code": float64(429), "message": "rate limited", "status": "RESOURCE_EXHAUSTED", "details": []any{map[string]any{"@type": "type.googleapis.com/google.rpc.RetryInfo", "retryDelay": "2s"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			tc.write(w, err)
			var got map[string]any
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || !reflect.DeepEqual(got, tc.want) || w.Code != 429 || w.Header().Get("Retry-After") != "2" {
				t.Fatalf("status=%d headers=%v body=%s want=%+v", w.Code, w.Header(), w.Body, tc.want)
			}
		})
	}
	w := httptest.NewRecorder()
	writeGeminiRequestError(w, &aistudio.RPCError{StatusCode: 429})
	if w.Header().Get("Retry-After") != "" || strings.Contains(w.Body.String(), "details") {
		t.Fatalf("invented retry hint: %s", w.Body)
	}
	w = httptest.NewRecorder()
	writeGeminiUploadFailure(w, &http.MaxBytesError{Limit: 1}, "final")
	var payload map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if w.Code != 413 || w.Header().Get("X-Goog-Upload-Status") != "final" || payload["error"].(map[string]any)["status"] != "INVALID_ARGUMENT" || w.Header().Get("Retry-After") != "" {
		t.Fatalf("upload size error changed: status=%d headers=%v body=%s", w.Code, w.Header(), w.Body)
	}
}

type requestErrorTestService struct {
	err          error
	modelsError  bool
	eventError   bool
	uploadOK     bool
	transcribeOK bool
}

func (s requestErrorTestService) Models(context.Context) ([]aistudio.Model, error) {
	if s.modelsError {
		return nil, s.err
	}
	return []aistudio.Model{{ID: "test", Methods: []string{"generateContent", "predictLongRunning"}}}, nil
}

func (s requestErrorTestService) Generate(context.Context, aistudio.GenerateRequest) (<-chan aistudio.Event, error) {
	if s.eventError {
		return testEventStream(aistudio.Event{Kind: aistudio.EventError, Err: s.err}), nil
	}
	return nil, s.err
}

func (s requestErrorTestService) CountTokens(context.Context, aistudio.TokenCountRequest) (aistudio.TokenCount, error) {
	return aistudio.TokenCount{}, s.err
}

func (s requestErrorTestService) Embed(context.Context, aistudio.EmbeddingRequest) (aistudio.EmbeddingResult, error) {
	return aistudio.EmbeddingResult{}, s.err
}

func (s requestErrorTestService) UploadFile(context.Context, aistudio.UploadRequest) (aistudio.FileRef, error) {
	if s.uploadOK {
		return aistudio.FileRef{ID: "file"}, nil
	}
	return aistudio.FileRef{}, s.err
}

func (s requestErrorTestService) FileMetadata(context.Context, string) (aistudio.FileMetadata, error) {
	return aistudio.FileMetadata{}, s.err
}

func (s requestErrorTestService) ListFiles(context.Context) ([]aistudio.FileMetadata, error) {
	return nil, s.err
}

func (s requestErrorTestService) DownloadFile(context.Context, string) (aistudio.MediaStream, error) {
	return aistudio.MediaStream{}, s.err
}

func (s requestErrorTestService) DeleteFile(context.Context, string) error { return s.err }

func (s requestErrorTestService) GenerateVideo(context.Context, aistudio.VideoRequest) (aistudio.VideoOperation, error) {
	return aistudio.VideoOperation{}, s.err
}

func (s requestErrorTestService) GetGenerateVideoOperation(context.Context, string) (aistudio.VideoOperation, error) {
	return aistudio.VideoOperation{}, s.err
}

func (s requestErrorTestService) ListVideos(context.Context) ([]aistudio.VideoOperation, error) {
	return nil, s.err
}

func (s requestErrorTestService) DeleteVideo(context.Context, string) error { return s.err }

func (s requestErrorTestService) Transcribe(context.Context, aistudio.TranscriptionRequest) (aistudio.TranscriptionResult, error) {
	if s.transcribeOK {
		return aistudio.TranscriptionResult{Text: "transcript"}, nil
	}
	return aistudio.TranscriptionResult{}, s.err
}

func TestRetryMetadataHTTP(t *testing.T) {
	failure := fmt.Errorf("wrapped: %w", &aistudio.RPCError{StatusCode: 429, RetryDelay: 1500 * time.Millisecond, Message: "limited"})
	assertRetry := func(t *testing.T, response *http.Response, raw []byte, gemini bool) {
		t.Helper()
		if response.StatusCode != 429 || response.Header.Get("Retry-After") != "2" {
			t.Fatalf("status=%d headers=%v body=%s", response.StatusCode, response.Header, raw)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		errBody := payload["error"].(map[string]any)
		message := "limited"
		if !gemini {
			message += ". Please try again in 2s."
		}
		if errBody["message"] != message {
			t.Fatalf("public upstream reason changed: %s", raw)
		}
		if gemini && !reflect.DeepEqual(errBody["details"], []any{map[string]any{"@type": "type.googleapis.com/google.rpc.RetryInfo", "retryDelay": "2s"}}) {
			t.Errorf("Gemini retry info=%+v", errBody)
		}
	}
	var multipartBody bytes.Buffer
	form := multipart.NewWriter(&multipartBody)
	for name, value := range map[string]string{"model": "test", "purpose": "user_data"} {
		if err := form.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("file", "sample.wav")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("RIFF0000WAVEdata")); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	multipartHeaders := http.Header{"Content-Type": {form.FormDataContentType()}}
	anthropicHeaders := http.Header{"Anthropic-Version": {"2023-06-01"}}
	for _, tc := range []struct {
		method, path, body, stage string
		headers                   http.Header
	}{
		{http.MethodGet, "/v1/models", "", "models", nil},
		{http.MethodGet, "/v1/models/test", "", "models", nil},
		{http.MethodGet, "/v1/models", "", "models", anthropicHeaders},
		{http.MethodGet, "/v1/models/test", "", "models", anthropicHeaders},
		{http.MethodGet, "/v1beta/models", "", "models", nil},
		{http.MethodGet, "/v1beta/models/test", "", "models", nil},
		{http.MethodPost, "/v1/responses/input_tokens", `{"model":"test","input":"hi"}`, "", nil},
		{http.MethodPost, "/v1/messages/count_tokens", `{"model":"test","messages":[{"role":"user","content":"hi"}]}`, "", nil},
		{http.MethodPost, "/v1beta/models/test:countTokens", `{"contents":[{"parts":[{"text":"hi"}]}]}`, "", nil},
		{http.MethodPost, "/v1/embeddings", `{"model":"test","input":"hi"}`, "", nil},
		{http.MethodPost, "/v1beta/models/test:embedContent", `{"content":{"parts":[{"text":"hi"}]}}`, "", nil},
		{http.MethodPost, "/v1/images/generations", `{"model":"test","prompt":"draw"}`, "models", nil},
		{http.MethodPost, "/v1/images/generations", `{"model":"test","prompt":"draw"}`, "", nil},
		{http.MethodPost, "/v1/audio/speech", `{"model":"test","input":"hi"}`, "", nil},
		{http.MethodPost, "/v1/audio/speech", `{"model":"test","input":"hi"}`, "event", nil},
		{http.MethodPost, "/v1/audio/transcriptions", multipartBody.String(), "", multipartHeaders},
		{http.MethodPost, "/v1/audio/translations", multipartBody.String(), "models", multipartHeaders},
		{http.MethodPost, "/v1/audio/translations", multipartBody.String(), "", multipartHeaders},
		{http.MethodPost, "/v1/audio/translations", multipartBody.String(), "translate", multipartHeaders},
		{http.MethodPost, "/v1/videos", `{"prompt":"draw"}`, "models", nil},
		{http.MethodPost, "/v1/videos", `{"model":"test","prompt":"draw"}`, "", nil},
		{http.MethodGet, "/v1/videos", "", "", nil},
		{http.MethodGet, "/v1/videos/video", "", "", nil},
		{http.MethodDelete, "/v1/videos/video", "", "", nil},
		{http.MethodPost, "/v1beta/models/test:predictLongRunning", `{"instances":[{"prompt":"draw"}]}`, "", nil},
		{http.MethodGet, "/v1beta/operations/video", "", "", nil},
		{http.MethodGet, "/v1/files", "", "", nil},
		{http.MethodGet, "/v1/files", "", "", anthropicHeaders},
		{http.MethodGet, "/v1/files/file", "", "", nil},
		{http.MethodDelete, "/v1/files/file", "", "", anthropicHeaders},
		{http.MethodPost, "/v1/files", multipartBody.String(), "", multipartHeaders},
		{http.MethodPost, "/v1/files", multipartBody.String(), "metadata", multipartHeaders},
		{http.MethodGet, "/v1beta/files", "", "", nil},
		{http.MethodGet, "/v1beta/files/" + geminiFileID("file"), "", "", nil},
		{http.MethodDelete, "/v1beta/files/" + geminiFileID("file"), "", "", nil},
	} {
		t.Run(tc.method+tc.path+"/"+tc.stage+tc.headers.Get("Anthropic-Version"), func(t *testing.T) {
			service := requestErrorTestService{err: failure, modelsError: tc.stage == "models", eventError: tc.stage == "event", uploadOK: tc.stage == "metadata", transcribeOK: tc.stage == "translate"}
			response, raw := protocolTestRequest(t, newProtocolTestServer(t, service), tc.method, tc.path, tc.body, tc.headers)
			assertRetry(t, response, raw, strings.HasPrefix(tc.path, "/v1beta/"))
		})
	}
	for _, eventError := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages", "/v1/interactions", "/v1beta/models/test:generateContent"} {
				t.Run(fmt.Sprintf("%s/event=%t/stream=%t", path, eventError, stream), func(t *testing.T) {
					if stream && strings.HasPrefix(path, "/v1beta/") {
						path = "/v1beta/models/test:streamGenerateContent?alt=sse"
					}
					body := fmt.Sprintf(`{"model":"test","messages":[{"role":"user","content":"hi"}],"input":"hi","contents":[{"parts":[{"text":"hi"}]}],"stream":%t}`, stream)
					response, raw := protocolTestRequest(t, newProtocolTestServer(t, requestErrorTestService{err: failure, eventError: eventError}), http.MethodPost, path, body, nil)
					assertRetry(t, response, raw, strings.HasPrefix(path, "/v1beta/") || path == "/v1/interactions")
				})
			}
		}
	}
	t.Run("resumable_upload", func(t *testing.T) {
		s := newProtocolTestServer(t, requestErrorTestService{err: failure})
		response, raw := protocolTestRequest(t, s, http.MethodPost, "/upload/v1beta/files", `{}`, http.Header{
			"X-Goog-Upload-Protocol": {"resumable"}, "X-Goog-Upload-Command": {"start"}, "X-Goog-Upload-Header-Content-Type": {"audio/wav"},
		})
		if response.StatusCode != http.StatusOK {
			t.Fatalf("start upload: %d %s", response.StatusCode, raw)
		}
		path := strings.TrimPrefix(response.Header.Get("X-Goog-Upload-URL"), s.URL)
		response, raw = protocolTestRequest(t, s, http.MethodPost, path, "RIFF0000WAVEdata", http.Header{"X-Goog-Upload-Command": {"upload, finalize"}})
		assertRetry(t, response, raw, true)
		if response.Header.Get("X-Goog-Upload-Status") != "final" {
			t.Errorf("upload status header lost: %v", response.Header)
		}
	})
}

func TestValidationErrorsKeepProtocolShape(t *testing.T) {
	s := newProtocolTestServer(t, requestErrorTestService{err: &aistudio.RPCError{StatusCode: 429, RetryDelay: time.Second}})
	for _, tc := range []struct{ path, body, protocol string }{
		{"/v1/chat/completions", `{}`, "openai"},
		{"/v1/chat/completions", `{"model":"test","functions":[42]}`, "openai"},
		{"/v1/responses", `{"model":"test","reasoning":42}`, "openai"},
		{"/v1/responses", `{"model":"test","previous_response_id":"missing"}`, "openai"},
		{"/v1/images/generations", `{"model":"test","prompt":"draw","n":-1}`, "openai"},
		{"/v1/messages", `{"model":"test","thinking":{"type":"invalid"}}`, "anthropic"},
		{"/v1beta/models/test:generateContent", `{"generationConfig":{"candidateCount":99}}`, "gemini"},
		{"/v1beta/models/test:generateContent", `{"contents":[{"role":"bad","parts":[{"text":"hi"}]}]}`, "gemini"},
	} {
		t.Run(tc.path+"/"+tc.body, func(t *testing.T) {
			response, raw := protocolTestRequest(t, s, http.MethodPost, tc.path, tc.body, nil)
			if response.StatusCode != 400 || response.Header.Get("Retry-After") != "" {
				t.Fatalf("validation error changed: status=%d headers=%v body=%s", response.StatusCode, response.Header, raw)
			}
			var payload map[string]any
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatal(err)
			}
			body := payload["error"].(map[string]any)
			switch tc.protocol {
			case "openai":
				if len(body) != 4 || body["type"] != "invalid_request_error" || body["code"] != "invalid_request" || body["param"] != nil {
					t.Errorf("OpenAI validation shape=%s", raw)
				}
			case "anthropic":
				if len(body) != 2 || payload["type"] != "error" || body["type"] != "invalid_request_error" {
					t.Errorf("Anthropic validation shape=%s", raw)
				}
			case "gemini":
				if len(body) != 3 || body["code"] != float64(400) || body["status"] != "INVALID_ARGUMENT" {
					t.Errorf("Gemini validation shape=%s", raw)
				}
			}
		})
	}
}

// TestPublicErrorReason 验证公开错误为英文且不含账户邮箱，上游错误给出上游原始消息，5xx 带官方英文开头，请求记录保留完整原因
func TestPublicErrorReason(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		status   int
		contains string
		prefix   string
	}{
		{
			name: "上游错误",
			err: fmt.Errorf("发送 AI Studio GenerateContent: %w", &aistudio.RPCError{
				Method: "GenerateContent", StatusCode: http.StatusForbidden, Code: 7, Message: "The caller does not have permission",
			}),
			status: http.StatusForbidden, contains: "The caller does not have permission",
		},
		{
			name: "账户都不可调度",
			err: &aistudio.AccountsNotReadyError{
				Reasons: []string{"a@example.com 需要重新登录", "b@example.com 需要重新登录", "c@example.com 服务受限"},
				States:  []aistudio.AccountState{aistudio.AccountAuthRequired, aistudio.AccountAuthRequired, aistudio.AccountRestricted},
			},
			status: http.StatusServiceUnavailable, contains: "sign-in required: 2, service restricted: 1", prefix: "Service unavailable: ",
		},
		{
			name: "账户均在冷却",
			err: &aistudio.AllCoolingError{
				ModelID: "gemini-3.8-flash", Until: time.Now().Add(time.Hour),
				Reason: "每日限额: " + (&aistudio.RPCError{Method: "GenerateContent", StatusCode: http.StatusTooManyRequests, Code: 8, Message: "You've reached your usage limit"}).Error(),
			},
			status: http.StatusTooManyRequests, contains: "gemini-3.8-flash",
		},
		{
			name:   "资源绑定账户",
			err:    fmt.Errorf("读取文件: %w", errors.New("资源 files/abc 已绑定账户 a@example.com")),
			status: http.StatusBadGateway, contains: "files/abc", prefix: "Internal server error: ",
		},
		{
			name: "代理连不上",
			err: fmt.Errorf("发送 AI Studio GenerateContent: %w: %w", aistudio.ErrProtectedTransport, &url.Error{
				Op: "Post", URL: "https://alkalimakersuite-pa.clients6.google.com/GenerateContent",
				Err: &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7890}, Err: errors.New("connection refused")},
			}),
			status: http.StatusBadGateway, contains: "dial tcp 127.0.0.1:7890: connection refused", prefix: "Internal server error: Network error: ",
		},
		{
			name:   "参数无效",
			err:    fmt.Errorf("%w: media_resolution 必须是 low、medium 或 high", aistudio.ErrInvalidArgument),
			status: http.StatusBadRequest, contains: "media_resolution",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			metadata := &accessLogMetadata{}
			writeOpenAIRequestError(&accessLogResponseWriter{ResponseWriter: recorder, metadata: metadata}, test.err)
			var body struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			message := body.Error.Message
			if recorder.Code != test.status || !strings.Contains(message, test.contains) || !strings.HasPrefix(message, test.prefix) {
				t.Fatalf("状态 %d 消息 %q", recorder.Code, message)
			}
			if strings.Contains(message, "@") || strings.Contains(message, "GenerateContent") || strings.ContainsFunc(message, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				t.Fatalf("公开错误带邮箱、上游方法或中文: %q", message)
			}
			if metadata.err != test.err.Error() {
				t.Fatalf("请求记录 %q", metadata.err)
			}
		})
	}
}

func TestInlineMediaDriveRequiredErrorShapes(t *testing.T) {
	t.Run("oversized", func(t *testing.T) {
		err := &aistudio.InlineMediaDriveRequiredError{
			SizeBytes:   250 << 20,
			InlineLimit: 200 << 20,
		}

		t.Run("openai", func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeOpenAIRequestError(rec, err)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("status=%d want 413", rec.Code)
			}
			var body struct {
				Error struct {
					Message string  `json:"message"`
					Type    string  `json:"type"`
					Param   *string `json:"param"`
					Code    string  `json:"code"`
				} `json:"error"`
			}
			if decErr := json.Unmarshal(rec.Body.Bytes(), &body); decErr != nil {
				t.Fatal(decErr)
			}
			if body.Error.Type != "invalid_request_error" || body.Error.Code != "file_too_large" || body.Error.Param != nil {
				t.Fatalf("unexpected openai error: %+v", body.Error)
			}
			if !strings.Contains(body.Error.Message, "250 MiB") || !strings.Contains(body.Error.Message, "200 MiB") || !strings.Contains(body.Error.Message, "Google Drive authorization") {
				t.Fatalf("message missing real reason: %q", body.Error.Message)
			}
		})

		t.Run("anthropic", func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeAnthropicRequestError(rec, err)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("status=%d want 413", rec.Code)
			}
			var body struct {
				Type  string `json:"type"`
				Error struct {
					Type    string `json:"type"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if decErr := json.Unmarshal(rec.Body.Bytes(), &body); decErr != nil {
				t.Fatal(decErr)
			}
			if body.Type != "error" || body.Error.Type != "request_too_large" {
				t.Fatalf("unexpected anthropic error: %+v", body)
			}
			if !strings.Contains(body.Error.Message, "250 MiB") || !strings.Contains(body.Error.Message, "200 MiB") {
				t.Fatalf("message missing size/limit: %q", body.Error.Message)
			}
		})

		t.Run("gemini", func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeGeminiRequestError(rec, err)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d want 400", rec.Code)
			}
			var body struct {
				Error struct {
					Code    int    `json:"code"`
					Status  string `json:"status"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if decErr := json.Unmarshal(rec.Body.Bytes(), &body); decErr != nil {
				t.Fatal(decErr)
			}
			if body.Error.Code != http.StatusBadRequest || body.Error.Status != "INVALID_ARGUMENT" {
				t.Fatalf("unexpected gemini error: %+v", body.Error)
			}
			if !strings.Contains(body.Error.Message, "Google Drive authorization") {
				t.Fatalf("message missing Drive auth reason: %q", body.Error.Message)
			}
		})

		t.Run("interactions", func(t *testing.T) {
			event := interactionErrorEvent(err, "1")
			errObj := event["error"].(map[string]any)
			if errObj["code"] != "INVALID_ARGUMENT" || !strings.Contains(errObj["message"].(string), "250 MiB") {
				t.Fatalf("unexpected interaction error event: %+v", event)
			}
		})
	})

	for _, tc := range []struct {
		name          string
		quotaExceeded bool
		wantReason    string
	}{
		{name: "drive_only_type_auth", quotaExceeded: false, wantReason: "Google Drive authorization"},
		{name: "drive_only_type_quota", quotaExceeded: true, wantReason: "Google Drive storage quota is full"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := &aistudio.InlineMediaDriveRequiredError{
				SizeBytes:     1 << 20,
				InlineLimit:   200 << 20,
				QuotaExceeded: tc.quotaExceeded,
				DriveOnlyMIME: "application/zip",
			}
			if strings.Contains(err.Error(), "exceeds inline limit") {
				t.Fatalf("contradictory oversized message for 1 MiB zip: %q", err.Error())
			}

			t.Run("openai", func(t *testing.T) {
				rec := httptest.NewRecorder()
				writeOpenAIRequestError(rec, err)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status=%d want 400", rec.Code)
				}
				var body struct {
					Error struct {
						Message string `json:"message"`
						Type    string `json:"type"`
						Code    string `json:"code"`
					} `json:"error"`
				}
				if decErr := json.Unmarshal(rec.Body.Bytes(), &body); decErr != nil {
					t.Fatal(decErr)
				}
				if body.Error.Type != "invalid_request_error" || body.Error.Code != "invalid_request" {
					t.Fatalf("unexpected openai error: %+v", body.Error)
				}
				if !strings.Contains(body.Error.Message, "application/zip") || !strings.Contains(body.Error.Message, tc.wantReason) {
					t.Fatalf("unexpected message: %q", body.Error.Message)
				}
			})

			t.Run("anthropic", func(t *testing.T) {
				rec := httptest.NewRecorder()
				writeAnthropicRequestError(rec, err)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status=%d want 400", rec.Code)
				}
				var body struct {
					Type  string `json:"type"`
					Error struct {
						Type    string `json:"type"`
						Message string `json:"message"`
					} `json:"error"`
				}
				if decErr := json.Unmarshal(rec.Body.Bytes(), &body); decErr != nil {
					t.Fatal(decErr)
				}
				if body.Type != "error" || body.Error.Type != "invalid_request_error" {
					t.Fatalf("unexpected anthropic error: %+v", body)
				}
			})

			t.Run("gemini", func(t *testing.T) {
				rec := httptest.NewRecorder()
				writeGeminiRequestError(rec, err)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status=%d want 400", rec.Code)
				}
				var body struct {
					Error struct {
						Code    int    `json:"code"`
						Status  string `json:"status"`
						Message string `json:"message"`
					} `json:"error"`
				}
				if decErr := json.Unmarshal(rec.Body.Bytes(), &body); decErr != nil {
					t.Fatal(decErr)
				}
				if body.Error.Code != http.StatusBadRequest || body.Error.Status != "FAILED_PRECONDITION" {
					t.Fatalf("unexpected gemini error: %+v", body.Error)
				}
			})

			t.Run("interactions", func(t *testing.T) {
				event := interactionErrorEvent(err, "1")
				errObj := event["error"].(map[string]any)
				if errObj["code"] != "FAILED_PRECONDITION" || strings.Contains(errObj["message"].(string), "exceeds inline limit") || !strings.Contains(errObj["message"].(string), tc.wantReason) {
					t.Fatalf("unexpected interaction error event: %+v", event)
				}
			})
		})
	}
}
