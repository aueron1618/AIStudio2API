package camoufoxnative

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Mag1cFall/AIStudio2API/internal/waa/mozjs"
)

func TestHeadlessMemoryPreferences(t *testing.T) {
	prefs, err := firefoxPreferences("", "")
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Headless: true, SharedBrowser: true, StorageStatePath: filepath.Join(t.TempDir(), "storage-state.json")}
	applyLaunchPreferences(prefs, nil, opts, runtime.GOOS)
	if prefs["dom.ipc.processPrelaunch.enabled"] != false || prefs["browser.cache.memory.enable"] != false ||
		prefs["image.mem.surfacecache.max_size_kb"] != 32*1024 || prefs["browser.sessionhistory.max_total_viewers"] != 0 {
		t.Fatal("headless workers need bounded idle resources")
	}
	active := containerRenderStateExpr(10, "fixture", true, interactiveFrameRate, 1, 0, 0)
	if prefs["layout.frame_rate"] != interactiveFrameRate || !strings.Contains(active, `"gfx.display.frame-rate-divisor", 1`) {
		t.Fatal("headless workers must start at the interactive frame rate before becoming idle")
	}
	idle := containerRenderStateExpr(10, "fixture", false, interactiveFrameRate, interactiveFrameRate, 0, 0)
	if !strings.Contains(idle, `"gfx.display.frame-rate-divisor", `+strconv.Itoa(interactiveFrameRate)) || !strings.Contains(idle, "renderLayers = false") {
		t.Fatal("ready headless workers must retain idle division and stop rendering")
	}
	for key, value := range prefs {
		if _, err := firefoxPrefLiteral(value); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	for _, key := range []string{"fission.autostart", "security.sandbox.content.level", "webgl.disabled", "permissions.default.image"} {
		if _, ok := prefs[key]; ok {
			t.Fatalf("memory preferences must not override %s", key)
		}
	}
	base, err := firefoxPreferences("", "")
	if err != nil {
		t.Fatal(err)
	}
	applyLaunchPreferences(base, nil, Options{}, runtime.GOOS)
	if _, ok := base["image.mem.surfacecache.max_size_kb"]; ok {
		t.Fatal("headed login must keep its default cache preferences")
	}
	if _, ok := base["gfx.display.frame-rate-divisor"]; ok {
		t.Fatal("headed login must not inherit the worker refresh divisor")
	}
}

func TestDecodeProtectedData(t *testing.T) {
	chunks := []string{"", "YQ==", "YmM=", "ZGVm"}
	var output []byte
	for _, chunk := range chunks {
		data, err := decodeProtectedData(chunk)
		if err != nil {
			t.Fatal(err)
		}
		output = append(output, data...)
	}
	if string(output) != "abcdef" {
		t.Fatalf("decoded = %q", output)
	}
	for _, invalid := range []string{"YQ==!", "!", "YQ", "YQ=", base64.StdEncoding.EncodeToString(make([]byte, protectedChunkBytes+1))} {
		if data, err := decodeProtectedData(invalid); err == nil || data != nil {
			t.Fatalf("invalid base64 %q must not return partial data", invalid)
		}
	}
	if data, err := decodeProtectedData(""); err != nil || data != nil {
		t.Fatal("empty chunks must not allocate a buffer")
	}
	if data, err := decodeProtectedData(base64.StdEncoding.EncodeToString(make([]byte, protectedChunkBytes))); err != nil || len(data) != protectedChunkBytes {
		t.Fatal("64 KiB boundary must be accepted")
	}
}

func TestProtectedBodyReleasesBuffer(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	body := &protectedResponseBody{buffer: []byte("abc"), done: true, cancel: cancel}
	defer body.Close()
	if n, err := body.Read(nil); n != 0 || err != nil || len(body.buffer) != 3 {
		t.Fatal("empty read consumed data")
	}
	got, err := io.ReadAll(body)
	if err != nil || string(got) != "abc" || body.buffer != nil {
		t.Fatalf("read = %q, %v; retained buffer = %v", got, err, body.buffer)
	}
	body.buffer = make([]byte, 1024)
	if err := body.Close(); err != nil || body.buffer != nil {
		t.Fatal("close retained unread data")
	}
}

// mockProtectedXHR executes the production scripts with explicit XHR progress.
// The encoder implements the standard encodeInto contract, including byte limits.
type protectedTestVM struct {
	cx     *mozjs.Context
	global mozjs.Handle
}

func mockProtectedXHR(t *testing.T) *protectedTestVM {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	cx, err := mozjs.NewContext(mozjs.Options{HeapBytes: 64 << 20, Locale: "en-US"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cx.Close)
	global, err := cx.NewGlobal(0, "UTC", "en-US")
	if err != nil {
		t.Fatal(err)
	}
	vm := &protectedTestVM{cx: cx, global: global}
	btoa, err := cx.NewFunction(global, "btoa", 1, func(call *mozjs.Call) error {
		value := call.ArgString(0)
		data := make([]byte, 0, len(value))
		for _, ch := range value {
			data = append(data, byte(ch))
		}
		call.Return(mozjs.String(base64.StdEncoding.EncodeToString(data)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cx.Set(global, "btoa", mozjs.Object(btoa)); err != nil {
		t.Fatal(err)
	}
	cx.Release(btoa)
	runProtectedJS(t, vm, `
var page = {}, xhr, request, messages = [], sendError = false;
var performance = {now: () => Date.now()};
var listeners = new Map();
var addEventListener = (name, fn) => { if (!listeners.has(name)) listeners.set(name, new Set()); listeners.get(name).add(fn); };
var removeEventListener = (name, fn) => listeners.get(name)?.delete(fn);
var TextEncoder = class {
  encodeInto(text, target) {
    let read = 0, written = 0;
    for (const character of text) {
      let code = character.codePointAt(0);
      if (code >= 0xd800 && code <= 0xdfff) code = 0xfffd;
      const bytes = code < 0x80 ? [code] : code < 0x800 ? [0xc0 | code >> 6, 0x80 | code & 63] :
        code < 0x10000 ? [0xe0 | code >> 12, 0x80 | code >> 6 & 63, 0x80 | code & 63] :
        [0xf0 | code >> 18, 0x80 | code >> 12 & 63, 0x80 | code >> 6 & 63, 0x80 | code & 63];
      if (written + bytes.length > target.length) break;
      target.set(bytes, written);
      read += character.length;
      written += bytes.length;
    }
    return {read, written};
  }
};
var XMLHttpRequest = class {
  constructor() { xhr = this; this.readyState = 0; this.responseText = ''; this.status = 200; this.headers = []; this.listeners = new Map(); }
  addEventListener(name, fn) { if (!this.listeners.has(name)) this.listeners.set(name, new Set()); this.listeners.get(name).add(fn); }
  removeEventListener(name, fn) { this.listeners.get(name)?.delete(fn); }
  fire(name) { this['on' + name]?.(); for (const fn of this.listeners.get(name) || []) fn(); }
  open(method, url) { this.method = method; this.url = url; this.readyState = 1; }
  setRequestHeader(name, value) { this.headers.push([name, value]); }
  getAllResponseHeaders() { return 'Content-Type: application/json+protobuf\r\nX-Test: yes\r\n'; }
  send(body) {
    if (sendError) throw new Error('send failed');
    this.body = body;
    this.readyState = 2;
  }
  abort() {
    this.aborted = true;
    if (this.readyState > 0 && this.readyState < 4) this.fire('abort');
    this.readyState = 0;
    this.responseText = '';
  }
};
var advance = (text, done) => {
  xhr.responseText += text;
  xhr.readyState = done ? 4 : 3;
  xhr.fire('progress');
  if (done) xhr.fire('load');
};
`)
	runProtectedJS(t, vm, "("+protectedSend+")(page, 'test', 'https://example.test', '[[\"Content-Type\",\"application/json\"]]', 'body', '', value => messages.push(value))")
	runProtectedJS(t, vm, `request = page.requests.get('test')`)
	return vm
}

func runProtectedJS(t *testing.T, vm *protectedTestVM, source string) mozjs.Value {
	t.Helper()
	value, err := vm.cx.Evaluate(vm.global, source, "memory_test.js", 1)
	if err != nil {
		t.Fatal(err)
	}
	vm.cx.RunJobs()
	vm.cx.ReleaseValue(value)
	return value
}

func TestProtectedXHRBoundsLargeChunks(t *testing.T) {
	for name, input := range map[string]string{
		"ascii": strings.Repeat("a", 9*protectedChunkBytes+17),
		"utf8":  strings.Repeat("a\u4e2d\U00020000", 9*protectedChunkBytes/8+17),
	} {
		t.Run(name, func(t *testing.T) {
			vm := mockProtectedXHR(t)
			if err := vm.cx.Set(vm.global, "input", mozjs.String(input)); err != nil {
				t.Fatal(err)
			}
			runProtectedJS(t, vm, `advance(input, true)`)
			if n := runProtectedJS(t, vm, `messages.filter(value => !value.startsWith('{')).length`).Number; n != 8 {
				t.Fatalf("backpressure queue = %g, want 8", n)
			}
			if !runProtectedJS(t, vm, `request.credit === 0 && xhr.withCredentials && xhr.method === 'POST' && xhr.body === 'body'`).Bool {
				t.Fatal("request lost XHR semantics or flow control")
			}
			var output []byte
			done := false
			for range 10 {
				raw := runProtectedJS(t, vm, `JSON.stringify(messages.splice(0))`).String
				var messages []string
				if err := json.Unmarshal([]byte(raw), &messages); err != nil {
					t.Fatal(err)
				}
				chunks := 0
				for _, message := range messages {
					if strings.HasPrefix(message, "{") {
						var control protectedMessage
						if err := json.Unmarshal([]byte(message), &control); err != nil || control.Error != "" {
							t.Fatalf("control = %s, error = %v", message, err)
						}
						done = done || control.Done
						continue
					}
					chunks++
					data, err := base64.StdEncoding.DecodeString(message)
					if err != nil || len(data) > protectedChunkBytes {
						t.Fatalf("unbounded or invalid chunk: %d, %v", len(data), err)
					}
					output = append(output, data...)
				}
				if chunks > 8 {
					t.Fatal("too many queued chunks")
				}
				if done {
					break
				}
				runProtectedJS(t, vm, "("+protectedGrant+")(page, 'test', '"+strconv.Itoa(chunks)+"')")
			}
			if !done || !bytes.Equal(output, []byte(input)) {
				t.Fatalf("stream truncated or corrupted: %d of %d bytes", len(output), len(input))
			}
			if !runProtectedJS(t, vm, `page.requests.size === 0 && request.xhr === null && xhr.responseText === '' && xhr.onprogress === null`).Bool {
				t.Fatal("completed stream retained XHR data or callbacks")
			}
		})
	}
}

func TestProtectedXHRAbortWhileBackpressured(t *testing.T) {
	for _, loaded := range []bool{false, true} {
		t.Run(strconv.FormatBool(loaded), func(t *testing.T) {
			vm := mockProtectedXHR(t)
			runProtectedJS(t, vm, `advance('x'.repeat(9 * 65536), `+strconv.FormatBool(loaded)+`)`)
			runProtectedJS(t, vm, `messages.length = 0`)
			runProtectedJS(t, vm, "("+protectedCancel+")(page, 'test')")
			if !runProtectedJS(t, vm, `page.requests.size === 0 && request.xhr === null && request.resume === null && xhr.responseText === '' && messages.length === 1 && JSON.parse(messages[0]).error.includes('AbortError')`).Bool {
				t.Fatal("aborted XHR retained data or kept producing")
			}
			runProtectedJS(t, vm, "("+protectedGrant+")(page, 'test', '8')")
			if runProtectedJS(t, vm, `messages.length`).Number != 1 {
				t.Fatal("grant revived an aborted XHR")
			}
		})
	}
}

func TestProtectedXHRNetworkErrorWhileBackpressured(t *testing.T) {
	vm := mockProtectedXHR(t)
	runProtectedJS(t, vm, `advance('x'.repeat(9 * 65536), false)`)
	if runProtectedJS(t, vm, `request.credit`).Number != 0 {
		t.Fatal("test requires an XHR suspended on credit")
	}
	runProtectedJS(t, vm, `messages.length = 0; xhr.onerror()`)
	if !runProtectedJS(t, vm, `page.requests.size === 0 && xhr.responseText === '' && messages.length === 1 && JSON.parse(messages[0]).error.includes('NetworkError')`).Bool {
		t.Fatal("network failure left a suspended XHR")
	}
}

func TestProtectedXHRPreservesSplitSurrogate(t *testing.T) {
	vm := mockProtectedXHR(t)
	runProtectedJS(t, vm, `advance('a\ud840', false)`)
	runProtectedJS(t, vm, `advance('\udc00b', true)`)
	raw := runProtectedJS(t, vm, `JSON.stringify(messages.filter(value => !value.startsWith('{')))`).String
	var chunks []string
	if err := json.Unmarshal([]byte(raw), &chunks); err != nil {
		t.Fatal(err)
	}
	var output []byte
	for _, chunk := range chunks {
		data, err := decodeProtectedData(chunk)
		if err != nil {
			t.Fatal(err)
		}
		output = append(output, data...)
	}
	if string(output) != "a\U00020000b" {
		t.Fatalf("split surrogate was corrupted: %q", output)
	}
}

func TestGenerateResponseBodyReleasesReadBuffers(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	body := &generateResponseBody{ctx: ctx, cancel: cancel, done: true, buffer: []byte("abc")}
	defer body.Close()
	if n, err := body.Read(nil); n != 0 || err != nil || len(body.buffer) != 3 {
		t.Fatal("empty read consumed buffered data")
	}
	got, err := io.ReadAll(body)
	if err != nil || string(got) != "abc" || body.buffer != nil {
		t.Fatalf("read = %q, %v; buffer = %v", got, err, body.buffer)
	}
	body.buffer, body.tail = []byte("unread"), []byte("suffix")
	if err := body.Close(); err != nil || body.buffer != nil || body.tail != nil || ctx.Err() == nil {
		t.Fatal("close did not cancel the read and discard its buffers")
	}
}

func TestGenerateCancelCallsRegisteredHandler(t *testing.T) {
	vm := mockProtectedXHR(t)
	got := runProtectedJS(t, vm, `(() => {
  let calls = 0;
  const view = {requests: new Map([['active', {cancel() { calls++; }}]])};
  const cancel = `+generateCancelFunction+`;
  cancel(view, 'missing');
  cancel(view, 'active');
  return calls;
})()`)
	if got.Number != 1 {
		t.Fatalf("cancel called the active handler %v times", got.Number)
	}
}

func TestGeneratePromptHeadPreservesCharacterBoundaries(t *testing.T) {
	for _, test := range []struct{ text, want string }{
		{"", ""},
		{"short", "short"},
		{strings.Repeat("a", promptFillLimit), strings.Repeat("a", promptFillLimit)},
		{strings.Repeat("\U00020000", promptFillLimit+1), strings.Repeat("\U00020000", promptFillLimit/2)},
	} {
		if got := promptHead(test.text); got != test.want {
			t.Fatalf("prompt head = %d bytes, want %d bytes of complete characters", len(got), len(test.want))
		}
	}
}

func newTestGenerateBody(t *testing.T) *generateResponseBody {
	t.Helper()
	worker := &Worker{}
	ctx, cancel := context.WithCancel(t.Context())
	body := &generateResponseBody{ctx: ctx, cancel: cancel, session: &generateSession{
		worker: worker, streamChannelID: "test", streamChannel: worker.openBridgeStream("test").channel,
	}}
	t.Cleanup(func() {
		if err := body.Close(); err != nil {
			t.Error(err)
		}
	})
	return body
}

func TestGenerateResponseBodyReadsQueuedChunks(t *testing.T) {
	body := newTestGenerateBody(t)
	stream := body.session.streamChannel
	want := []byte("a\u4e2d\U00020000z")
	// Split inside both multibyte characters, then read after the producer has finished.
	for _, chunk := range [][]byte{want[:2], want[2:5], want[5:]} {
		stream.push(base64.StdEncoding.EncodeToString(chunk))
	}
	stream.push(`{"done":true}`)
	got, err := io.ReadAll(body)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("read = %q, %v; want %q", got, err, want)
	}
	if !body.completed || len(body.session.worker.bridgeStreams) != 0 {
		t.Fatal("end of stream did not finish and unregister the response")
	}
}

func TestGenerateResponseBodyReportsStreamFailure(t *testing.T) {
	for _, name := range []string{"error frame", "disconnect"} {
		t.Run(name, func(t *testing.T) {
			body := newTestGenerateBody(t)
			stream := body.session.streamChannel
			stream.push(base64.StdEncoding.EncodeToString([]byte("partial")))
			wantErr := "interrupted"
			if name == "disconnect" {
				stream.finish(io.ErrUnexpectedEOF, false)
				wantErr = io.ErrUnexpectedEOF.Error()
			} else {
				stream.push(`{"error":"interrupted"}`)
			}
			got, err := io.ReadAll(body)
			if string(got) != "partial" || err == nil || err.Error() != wantErr {
				t.Fatalf("read = %q, %v; want partial data and error %q", got, err, wantErr)
			}
			if body.completed || len(body.session.worker.bridgeStreams) != 0 {
				t.Fatal("failed response was marked complete or remained registered")
			}
		})
	}
}

func TestGenerateResponseBodyCloseUnblocksRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body := newTestGenerateBody(t)
		released := 0
		body.release = func(completed, call bool) {
			released++
			if completed || call {
				t.Error("unread response released as complete or containing a call")
			}
		}
		read := make(chan error, 1)
		go func() {
			_, err := body.Read(make([]byte, 1))
			read <- err
		}()
		synctest.Wait()
		if err := body.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-read; !errors.Is(err, context.Canceled) {
			t.Fatalf("blocked read returned %v, want cancellation", err)
		}
		if err := body.Close(); err != nil || released != 1 || len(body.session.worker.bridgeStreams) != 0 {
			t.Fatalf("close = %v; releases = %d, registered streams = %d", err, released, len(body.session.worker.bridgeStreams))
		}
	})
}

func BenchmarkDecodeProtectedData(b *testing.B) {
	chunk := base64.StdEncoding.EncodeToString(make([]byte, 65536))
	chunks := []string{chunk, chunk, chunk, chunk, chunk, chunk, chunk, chunk}
	// 保留优化前的逐块扩容作为基线，便于在同一进程内复现分配量对比。
	b.Run("append-growth", func(b *testing.B) {
		b.SetBytes(8 * 65536)
		b.ReportAllocs()
		for b.Loop() {
			var buffer []byte
			for _, chunk := range chunks {
				var err error
				buffer, err = base64.StdEncoding.AppendDecode(buffer, []byte(chunk))
				if err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("streamed-blocks", func(b *testing.B) {
		b.SetBytes(8 * 65536)
		b.ReportAllocs()
		for b.Loop() {
			for _, chunk := range chunks {
				if _, err := decodeProtectedData(chunk); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}
