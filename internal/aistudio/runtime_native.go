package aistudio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/camoufoxnative"
	"github.com/Mag1cFall/AIStudio2API/internal/waa/prooftime"
)

// NativeWorker 将单个账户的 Camoufox 或 SpiderMonkey WAA runtime 适配为受保护请求 preparer
type NativeWorker struct {
	accountID string
	// runtimeMu 保护 runtime，重新载入页面后切换为新页面的 runtime
	runtimeMu   sync.RWMutex
	runtime     workerRuntime
	runtimeUses map[workerRuntime]*nativeRuntimeUse
	stopping    bool
	closeMu     sync.Mutex
	closing     *nativeCloseAttempt
	closeHolds  []func() error
	// camoufox 指向 Camoufox 后端 Worker，供无锁读取可用标签页数
	camoufox    *camoufoxnative.Worker
	reloadMu    sync.Mutex
	operationMu sync.Mutex
	stateMu     sync.RWMutex
	state       WorkerState
	// tabsMu 保护 tabs、onPage 与各页面的 holder、used、retired；tabs 是账户的各页面，第一个是主页面，其余是账户并发时按需打开的页面与重新载入前仍有请求在用、等其租约归还后关闭的页面
	tabsMu sync.Mutex
	tabs   []*pageTab
	// onPage 保存等待页面就绪的租约回调，租约取得页面时执行并移除，租约归还时清理
	onPage map[*AccountLease][]func(context.Context, workerRuntime)
	// readyPages 是 SpiderMonkey 后端当前未退役的可用页面数（0 表示仅主页面，-1 表示已关闭），供选号路径无锁读取
	readyPages atomic.Int32
	// openingDone is non-nil while a tab is opening. It and the other opening fields are protected by tabsMu.
	openingDone   chan struct{}
	openingCancel context.CancelFunc
	openErr       error
	tabsChanged   chan struct{}
}

type nativeRuntimeUse struct {
	requests  int
	retired   bool
	responses map[*nativeResponseBody]struct{}
}

type nativeCloseAttempt struct {
	done chan struct{}
	err  error
}

// ErrProtectedTransport 表示 SpiderMonkey 后端受保护请求在出口连接上失败，VM 与页面状态不受影响
var ErrProtectedTransport = errors.New("受保护请求网络错误")

var _ ProtectedPreparer = (*NativeWorker)(nil)
var _ ProtocolHeaderProvider = (*NativeWorker)(nil)

// camoufoxRuntime 是 Camoufox 后端的 workerRuntime，重新载入在同一浏览器中进行
type camoufoxRuntime struct {
	*camoufoxnative.Worker
}

// Reload 按官网冷启动重新载入页面：当前标签页空闲时在其中重新载入，有进行中的请求时在新标签页中载入并切换过去，原标签页在请求结束后关闭；返回同一 runtime
func (runtime camoufoxRuntime) Reload(ctx context.Context) (workerRuntime, error) {
	return runtime, runtime.Worker.Reload(ctx)
}

// SendProtected 在页面中以 fetch 发出写入 proof 后的完整正文
func (runtime camoufoxRuntime) SendProtected(ctx context.Context, rawURL string, headers http.Header, body protectedBody) (*camoufoxnative.ProtectedResponse, error) {
	return runtime.Worker.SendProtected(ctx, rawURL, headers, body.Bytes())
}

// MergeSetCookieHeaders 把账户在页面之外取得的响应 Cookie 写入浏览器
func (runtime camoufoxRuntime) MergeSetCookieHeaders(ctx context.Context, headers []string, requestURL string) error {
	var state StorageState
	if err := state.mergeSetCookieHeaders(headers, requestURL, time.Now(), true); err != nil {
		return err
	}
	encoded, err := json.Marshal(state.Cookies)
	if err != nil {
		return err
	}
	return runtime.Worker.SetCookies(ctx, encoded)
}

// ProtocolHeaders 返回页面的公共协议头，X-Goog-Ext-519733851-Bin 与官网页面一样由页面载入时 GetLoggingContext 的响应得出
func (runtime camoufoxRuntime) ProtocolHeaders(ctx context.Context) (http.Header, error) {
	headers, err := runtime.Worker.ProtocolHeaders(ctx)
	if err != nil {
		return nil, err
	}
	encoded, err := encodeJSPBFields(runtime.PageCatalog().Logging)
	if err != nil {
		return nil, fmt.Errorf("编码官网日志上下文: %w", err)
	}
	headers.Set("X-Goog-Ext-519733851-Bin", base64.StdEncoding.EncodeToString(encoded))
	return headers, nil
}

// NewNativeWorker 启动单个账户的 Camoufox WAA runtime
func NewNativeWorker(ctx context.Context, accountID string, options camoufoxnative.Options) (*NativeWorker, error) {
	runtime, err := camoufoxnative.Start(ctx, options)
	if err != nil {
		return nil, err
	}
	runtimeState := runtime.State()
	worker := &NativeWorker{
		accountID: accountID,
		runtime:   camoufoxRuntime{runtime},
		camoufox:  runtime,
		state: WorkerState{
			AccountID: accountID,
			Phase:     WorkerReady,
			PID:       runtimeState.PID,
			RuntimeID: "native-webdriver-bidi",
			PageURL:   runtimeState.PageURL,
		},
	}
	pageWorkers.Store(accountID, worker)
	return worker, nil
}

// pageGenerator 是在页面界面运行 GenerateContent 的 workerRuntime，页面应用点击 Run 后自己取 proof 并发出请求
type pageGenerator interface {
	Generate(context.Context, camoufoxnative.GenerateTurn) (*camoufoxnative.ProtectedResponse, error)
}

// functionContinuer 是能判断页面最后一轮是否为请求所回应的函数调用的 workerRuntime
type functionContinuer interface {
	ContinuesFunctionCall([]byte) bool
}

// skipFunctionTabKey 标记请求在函数调用标签页不可用后改走非界面取 proof 路径
type skipFunctionTabKey struct{}

// pageGeneratorFor runs typed, attachment, or matching function-result turns in the leased page without replacing reusable proofs.
func pageGeneratorFor(ctx context.Context, runtime workerRuntime, request ProtectedRequest) (pageGenerator, bool) {
	generator, ok := runtime.(pageGenerator)
	if !ok || request.Proof != "" || !strings.HasSuffix(request.URL, "/GenerateContent") {
		return nil, false
	}
	if _, typed := camoufoxnative.GeneratePrompt(request.Body); typed {
		return generator, true
	}
	if _, result := wireFunctionResult(request.Body); result {
		if ctx.Value(skipFunctionTabKey{}) != nil {
			return nil, false
		}
		continuer, ok := runtime.(functionContinuer)
		return generator, ok && continuer.ContinuesFunctionCall(request.Body)
	}
	if camoufoxnative.GenerateAttachments(request.Body) > 0 {
		return generator, true
	}
	return nil, false
}

// missingFunctionTab 判断请求本应在 Camoufox 函数调用标签页由页面取 proof，但该标签页已不可用
func missingFunctionTab(runtime workerRuntime, request ProtectedRequest) bool {
	if !strings.HasSuffix(request.URL, "/GenerateContent") {
		return false
	}
	if _, ok := runtime.(pageGenerator); !ok {
		return false
	}
	if _, ok := runtime.(functionContinuer); !ok {
		return false
	}
	_, result := wireFunctionResult(request.Body)
	return result
}

// resultSubmitter 是像官网用户一样在函数调用块中粘贴函数结果并点击提交后取 proof 的 workerRuntime
type resultSubmitter interface {
	SubmitProof(ctx context.Context, digest, result string, rounds int) (string, error)
}

// submitRounds 返回提交函数结果时页面对话的轮数：GenerateContent 正文中除最后一个函数结果外的 user 轮次数
func submitRounds(body []byte) int {
	fields, ok := wireArray(body)
	if !ok || len(fields) < 2 {
		return 1
	}
	contents, ok := wireArray(fields[1])
	if !ok {
		return 1
	}
	rounds := 0
	for _, raw := range contents {
		content, _ := wireArray(raw)
		var role string
		if len(content) > 1 && json.Unmarshal(content[1], &role) == nil && role == "user" {
			rounds++
		}
	}
	return max(rounds-1, 1)
}

// Prepare 生成 fresh proof，请求带 Proof 时沿用该 proof，正文原样返回，发送时在 ProofAt 处写入；在页面界面运行的 GenerateContent 由页面应用取 proof，只返回公共协议头
func (worker *NativeWorker) Prepare(ctx context.Context, request ProtectedRequest) (PreparedProtectedRequest, error) {
	if err := worker.waitClosingResponses(ctx); err != nil {
		return PreparedProtectedRequest{}, err
	}
	if request.ProofAt < 0 || request.ProofAt > len(request.Body)-len("null") || string(request.Body[request.ProofAt:request.ProofAt+len("null")]) != "null" {
		return PreparedProtectedRequest{}, fmt.Errorf("受保护请求缺少 WAA proof 占位")
	}
	if _, ok := pageGeneratorFor(ctx, worker.current(), request); ok {
		headers, err := worker.current().ProtocolHeaders(ctx)
		if err != nil {
			return PreparedProtectedRequest{}, err
		}
		return PreparedProtectedRequest{Body: request.Body, ProofAt: request.ProofAt, Headers: headers, PagePrompt: request.PagePrompt}, nil
	}
	proof, page := request.Proof, request.PagePrompt
	var headers http.Header
	var err error
	if proof == "" {
		gesture := ctx
		if !strings.HasSuffix(request.URL, "/GenerateTitle") {
			gesture = context.WithValue(ctx, userGestureKey{}, true)
		}
		_, rerun := ctx.Value(pageRerunKey{}).(int)
		generate := strings.HasSuffix(request.URL, "/GenerateContent")
		assistantGen := strings.HasSuffix(request.URL, "/StreamRunAgentTask") || strings.HasSuffix(request.URL, "/CodeAssistantOffline")
		result, submit := "", false
		if generate && request.PagePrompt == "" && !rerun {
			result, submit = wireFunctionResult(request.Body)
		}
		runBody := request.Body
		if assistantGen {
			runBody = nil
		}
		proof, page, headers, err = worker.proofAndHeaders(gesture, proofDigest(request), request.PagePrompt, runBody, (generate && (request.PagePrompt != "" || rerun)) || (assistantGen && request.PagePrompt != ""), result, submit)
	} else {
		headers, err = worker.current().ProtocolHeaders(ctx)
	}
	if err != nil {
		return PreparedProtectedRequest{}, err
	}
	return PreparedProtectedRequest{Body: request.Body, ProofAt: request.ProofAt, Headers: headers, Proof: proof, PagePrompt: page}, nil
}

// pageRunner 是按 GenerateContent 正文点击 Run 或 Rerun 后取 proof 的 workerRuntime，返回 proof 与粘贴进页面的提示词
type pageRunner interface {
	RunProof(ctx context.Context, digest, prompt string, body []byte) (string, string, error)
}

// proofAndHeaders 把 page 写入页面提示词后为 digest 生成 fresh proof，run 时写入后点击 Run，submit 时在函数调用块中粘贴函数结果 result 后点击提交，再取公共协议头；返回 proof、页面输入框中的提示词（run 时为页面实际粘贴的文本）与协议头
func (worker *NativeWorker) proofAndHeaders(ctx context.Context, digest, page string, body []byte, run bool, result string, submit bool) (string, string, http.Header, error) {
	lockStarted := time.Now()
	tab, err := worker.usePage(ctx)
	if err != nil {
		return "", "", nil, err
	}
	runtime, unlock := worker.lockPage(tab)
	defer unlock()
	prooftime.Observe(ctx, prooftime.Lock, time.Since(lockStarted))
	if err := ctx.Err(); err != nil {
		return "", "", nil, err
	}
	worker.runtimeMu.RLock()
	stopping := worker.stopping
	worker.runtimeMu.RUnlock()
	if stopping {
		return "", "", nil, errors.New("WAA runtime 已关闭")
	}
	worker.setPhase(WorkerBusy)
	var proof string
	submitter, submits := runtime.(resultSubmitter)
	if runner, ok := runtime.(pageRunner); ok && run {
		proof, page, err = runner.RunProof(ctx, digest, page, body)
	} else if submits && submit {
		proof, err = submitter.SubmitProof(ctx, digest, result, submitRounds(body))
	} else {
		proof, err = runtime.Proof(ctx, digest, page)
	}
	var headers http.Header
	if err == nil {
		headers, err = runtime.ProtocolHeaders(ctx)
	}
	if err != nil {
		if ctx.Err() != nil {
			worker.setPhase(WorkerReady)
		} else {
			worker.setPhase(WorkerFailed)
		}
		return "", "", nil, err
	}
	worker.setPhase(WorkerReady)
	return proof, page, headers, nil
}

// marshalWAAArray 把 wire 编码为与 json.Marshal 相同的 JSON 数组，返回正文与第 field 个元素（WAA proof 字段，取值为 nil）在正文中的起始字节
func marshalWAAArray(wire []any, field int) ([]byte, int, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	buffer.WriteByte('[')
	at := 0
	for index, item := range wire {
		if index > 0 {
			buffer.WriteByte(',')
		}
		if index == field-1 {
			at = buffer.Len()
		}
		if err := encoder.Encode(item); err != nil {
			return nil, 0, err
		}
		buffer.Truncate(buffer.Len() - 1)
	}
	buffer.WriteByte(']')
	return buffer.Bytes(), at, nil
}

// protectedBody 是发往上游的受保护请求正文：data 中第 at 字节起的 null 发送时换成 proof 的 JSON 字符串，proof 为空时原样发送
type protectedBody struct {
	data  []byte
	at    int
	proof []byte
}

// newProtectedBody 返回在 data 第 at 字节起的 null 处写入 proof 的正文，proof 为空时原样发送
func newProtectedBody(data []byte, at int, proof string) protectedBody {
	if proof == "" {
		return protectedBody{data: data}
	}
	encoded, _ := json.Marshal(proof)
	return protectedBody{data: data, at: at, proof: encoded}
}

// Len 返回发送的正文字节数
func (body protectedBody) Len() int {
	if body.proof == nil {
		return len(body.data)
	}
	return len(body.data) - len("null") + len(body.proof)
}

// Reader 依次读出 proof 之前的正文、proof 与其后的正文，不复制正文
func (body protectedBody) Reader() io.Reader {
	if body.proof == nil {
		return bytes.NewReader(body.data)
	}
	return io.MultiReader(bytes.NewReader(body.data[:body.at]), bytes.NewReader(body.proof), bytes.NewReader(body.data[body.at+len("null"):]))
}

// Bytes 返回写入 proof 后的完整正文
func (body protectedBody) Bytes() []byte {
	if body.proof == nil {
		return body.data
	}
	return slices.Concat(body.data[:body.at], body.proof, body.data[body.at+len("null"):])
}

// stringEnd 返回从 from 开始的 JSON 字符串内容之后结束引号的位置：前面连续反斜杠为偶数个的引号
func stringEnd(body []byte, from int) (int, bool) {
	for from <= len(body) {
		quote := bytes.IndexByte(body[from:], '"')
		if quote < 0 {
			return 0, false
		}
		quote += from
		escapes := 0
		for escapes < quote-from && body[quote-1-escapes] == '\\' {
			escapes++
		}
		if escapes%2 == 0 {
			return quote, true
		}
		from = quote + 1
	}
	return 0, false
}

// pageCountTokensDelayMin 是官网页面在 GenerateContent 发出后统计用户轮次 token 的最短时延，实际按官网实测在 [1970, 2150] ms 内抽样
const (
	pageCountTokensDelayMin  = 1970 * time.Millisecond
	pageCountTokensDelaySpan = 180 * time.Millisecond
)

// pageCountTokensDelay 返回官网页面伴随 CountTokens 的发出时延
func pageCountTokensDelay() time.Duration {
	return pageCountTokensDelayMin + rand.N(pageCountTokensDelaySpan)
}

// pageSubmitCountDelay 是官网页面提交函数结果、发出 GenerateContent 后统计函数调用与函数结果两轮 token 的最短时延，实际另加不超过 150 ms 的随机值
const pageSubmitCountDelay = 250 * time.Millisecond

// SendProtected 经账户 WAA runtime 流式发送已准备的请求，响应带实际写入的 proof
// Camoufox 后端未带 proof 的 GenerateContent 在页面界面运行，请求头、proof 与随后的 CountTokens 由页面应用产生
// 其余 GenerateContent 发出 pageCountTokensDelay 后由 runtime 以相同请求头统计页面提示词的 token
func (worker *NativeWorker) SendProtected(ctx context.Context, request ProtectedRequest) (*RPCResponse, error) {
	if err := worker.waitClosingResponses(ctx); err != nil {
		return nil, err
	}
	tab, err := worker.usePage(ctx)
	if err != nil {
		return nil, err
	}
	return worker.sendOnPage(ctx, worker.tabPage(tab), request)
}

// sendOnPage tracks the chosen runtime and lease until the response closes.
func (worker *NativeWorker) sendOnPage(ctx context.Context, runtime workerRuntime, request ProtectedRequest) (*RPCResponse, error) {
	worker.runtimeMu.Lock()
	if worker.stopping {
		worker.runtimeMu.Unlock()
		return nil, errors.New("WAA runtime 已关闭")
	}
	if worker.runtimeUses == nil {
		worker.runtimeUses = make(map[workerRuntime]*nativeRuntimeUse)
	}
	use := worker.runtimeUses[runtime]
	if use == nil {
		use = &nativeRuntimeUse{}
		worker.runtimeUses[runtime] = use
	}
	use.requests++
	worker.runtimeMu.Unlock()
	releaseLease := func() error { return nil }
	if lease, ok := AccountLeaseFromContext(ctx); ok {
		releaseLease = lease.Retain()
	}
	response, err := worker.sendProtected(ctx, runtime, request)
	if err != nil {
		worker.releaseRuntime(runtime, nil)
		return nil, errors.Join(err, releaseLease())
	}
	body := &nativeResponseBody{ReadCloser: response.Body, ctx: ctx, closing: make(chan struct{}), done: make(chan struct{})}
	body.release = func() {
		worker.releaseRuntime(runtime, body)
		if err := releaseLease(); err != nil {
			slog.Warn("账户租约释放失败", "account", worker.accountID, "error", err)
		}
	}
	worker.runtimeMu.Lock()
	if worker.stopping {
		worker.runtimeMu.Unlock()
		closeErr := response.Body.Close()
		body.release()
		return nil, errors.Join(errors.New("WAA runtime 已关闭"), closeErr)
	}
	if use := worker.runtimeUses[runtime]; use != nil {
		if use.responses == nil {
			use.responses = make(map[*nativeResponseBody]struct{})
		}
		use.responses[body] = struct{}{}
	}
	worker.runtimeMu.Unlock()
	response.Body = body
	return response, nil
}

func (worker *NativeWorker) sendProtected(ctx context.Context, runtime workerRuntime, request ProtectedRequest) (*RPCResponse, error) {
	if generator, ok := pageGeneratorFor(ctx, runtime, request); ok {
		return worker.generate(ctx, generator, request)
	}
	if request.Proof == "" && missingFunctionTab(runtime, request) {
		return nil, camoufoxnative.ErrFunctionTabUnavailable
	}
	if body, delay, ok := countTokensBody(request); ok {
		ctx = withFollowUp(ctx, followUp{URL: makerSuiteRPCURL + "CountTokens", Body: body, Delay: delay})
	}
	headers := request.Headers
	if strings.HasSuffix(request.URL, "/GenerateContent") || strings.HasSuffix(request.URL, "/StreamRunAgentTask") || strings.HasSuffix(request.URL, "/CodeAssistantOffline") {
		headers = headers.Clone()
		headers.Set("Priority", "u=0")
	}
	response, err := runtime.SendProtected(ctx, request.URL, headers, newProtectedBody(request.Body, request.ProofAt, request.Proof))
	if err != nil {
		var transport *url.Error
		if errors.As(err, &transport) {
			return nil, fmt.Errorf("%w: %w", ErrProtectedTransport, err)
		}
		if ctx.Err() == nil {
			worker.setPhase(WorkerFailed)
		}
		return nil, err
	}
	return &RPCResponse{
		StatusCode: response.StatusCode,
		Header:     response.Header,
		Body:       response.Body,
		Proof:      request.Proof,
	}, nil
}

func (worker *NativeWorker) releaseRuntime(runtime workerRuntime, body *nativeResponseBody) {
	worker.runtimeMu.Lock()
	use := worker.runtimeUses[runtime]
	if use == nil {
		worker.runtimeMu.Unlock()
		return
	}
	delete(use.responses, body)
	use.requests--
	closeRuntime := use.requests == 0 && use.retired && !worker.stopping
	worker.runtimeMu.Unlock()
	if closeRuntime {
		worker.closeMu.Lock()
		defer worker.closeMu.Unlock()
		if err := worker.closeRetiredRuntime(runtime); err != nil {
			slog.Warn("关闭已替换的 WAA runtime 失败", "error", err)
		}
	}
}

// Called with closeMu held; active responses keep the retired page alive.
func (worker *NativeWorker) retireRuntime(runtime workerRuntime) error {
	worker.runtimeMu.Lock()
	if worker.runtimeUses == nil {
		worker.runtimeUses = make(map[workerRuntime]*nativeRuntimeUse)
	}
	if worker.runtimeUses[runtime] == nil {
		worker.runtimeUses[runtime] = &nativeRuntimeUse{}
	}
	worker.runtimeUses[runtime].retired = true
	worker.runtimeMu.Unlock()
	return worker.closeRetiredRuntime(runtime)
}

func (worker *NativeWorker) closeRetiredRuntime(runtime workerRuntime) error {
	worker.runtimeMu.RLock()
	use := worker.runtimeUses[runtime]
	canClose := use != nil && use.retired && use.requests == 0 && !worker.stopping
	worker.runtimeMu.RUnlock()
	if !canClose {
		return nil
	}
	if err := runtime.Close(); err != nil {
		return err
	}
	worker.runtimeMu.Lock()
	delete(worker.runtimeUses, runtime)
	worker.runtimeMu.Unlock()
	return nil
}

type nativeResponseBody struct {
	io.ReadCloser
	ctx     context.Context
	once    sync.Once
	release func()
	closing chan struct{}
	done    chan struct{}
	err     error
}

func (body *nativeResponseBody) Read(buffer []byte) (int, error) {
	n, err := body.ReadCloser.Read(buffer)
	if err != nil {
		done := body.startClose()
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			<-done
		}
	}
	return n, err
}

func (body *nativeResponseBody) Close() error {
	<-body.startClose()
	return body.err
}

// Cancellation returns promptly, while Close and runtime release join the same
// source cleanup instead of making a still-stopping page available for reuse.
func (body *nativeResponseBody) startClose() <-chan struct{} {
	body.once.Do(func() {
		close(body.closing)
		go func() {
			defer close(body.done)
			body.err = body.ReadCloser.Close()
			body.release()
		}()
	})
	return body.done
}

// generate 在页面界面运行 GenerateContent，proof 绑定 request.Prompt 的 SHA-256；页面发出之前以当前界面步骤报告请求阶段，发出后报告等待响应头
func (worker *NativeWorker) generate(ctx context.Context, generator pageGenerator, request ProtectedRequest) (*RPCResponse, error) {
	digest := sha256.Sum256([]byte(request.Prompt))
	result, _ := wireFunctionResult(request.Body)
	worker.setPhase(WorkerBusy)
	response, err := generator.Generate(ctx, camoufoxnative.GenerateTurn{
		Body: request.Body, ProofStart: request.ProofAt, ProofEnd: request.ProofAt + len("null"), Digest: fmt.Sprintf("%x", digest), Result: result,
		Step: func(step camoufoxnative.GenerateStep) {
			if step == camoufoxnative.StepSent {
				if onSent := camoufoxnative.ProtectedSent(ctx); onSent != nil {
					onSent()
				}
				reportRequestPhase(ctx, RequestPhaseSendingUpstream)
				return
			}
			reportRequestPhase(ctx, RequestPhase(step))
		},
	})
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, camoufoxnative.ErrFunctionTabUnavailable) {
			worker.setPhase(WorkerReady)
		} else {
			worker.setPhase(WorkerFailed)
		}
		return nil, err
	}
	worker.setPhase(WorkerReady)
	return &RPCResponse{StatusCode: response.StatusCode, Header: response.Header, Body: response.Body, Proof: response.Proof}, nil
}

// countTokensBody 按官网页面对用户轮次的统计，以 GenerateContent 的模型构造 CountTokens 正文并返回发出时延：带页面提示词时统计页面提示词，提交函数结果时统计最后的函数调用与函数结果两轮；都不是时返回 false
func countTokensBody(generate ProtectedRequest) ([]byte, time.Duration, bool) {
	if !strings.HasSuffix(generate.URL, "/GenerateContent") {
		return nil, 0, false
	}
	fields, ok := wireArray(generate.Body)
	var model string
	if !ok || len(fields) < 2 || json.Unmarshal(fields[0], &model) != nil {
		return nil, 0, false
	}
	if generate.PagePrompt != "" {
		body, err := json.Marshal([]any{model, []any{[]any{[]any{[]any{nil, generate.PagePrompt}}, "user"}}})
		return body, pageCountTokensDelay(), err == nil
	}
	if _, result := wireFunctionResult(generate.Body); !result {
		return nil, 0, false
	}
	contents, ok := wireArray(fields[1])
	if !ok || len(contents) < 2 {
		return nil, 0, false
	}
	body, err := json.Marshal([]any{model, contents[len(contents)-2:]})
	return body, pageSubmitCountDelay + rand.N(150*time.Millisecond), err == nil
}

// storageStateProvider 允许进程内 runtime 直接返回 Cookie 状态，跳过 JSON 往返编解码
type storageStateProvider interface {
	StorageState(ctx context.Context) (StorageState, error)
}

// BrowserStorageState 返回账户 WAA runtime 当前 Cookie 状态
func (worker *NativeWorker) BrowserStorageState(ctx context.Context) (StorageState, error) {
	return browserStorageState(ctx, worker.current())
}

func browserStorageState(ctx context.Context, runtime workerRuntime) (StorageState, error) {
	if provider, ok := runtime.(storageStateProvider); ok {
		return provider.StorageState(ctx)
	}
	encoded, err := runtime.StorageCookies(ctx)
	if err != nil {
		return StorageState{}, err
	}
	var cookies []StateCookie
	if err := json.Unmarshal(encoded, &cookies); err != nil {
		return StorageState{}, fmt.Errorf("解析浏览器 Cookie: %w", err)
	}
	state := StorageState{Cookies: cookies}
	if err := state.Validate(); err != nil {
		return StorageState{}, err
	}
	return state, nil
}

// SendPageRPC 像官网页面一样在当前页面中发出一次 MakerSuite RPC：带页面的公共协议头与 rpc 的请求头，以页面当前的 Cookie 签名，Cookie 由页面自己附带
func (worker *NativeWorker) SendPageRPC(ctx context.Context, signer *Signer, rpc RPCRequest) (*RPCResponse, error) {
	runtime := worker.pageForRPC(ctx)
	state, err := browserStorageState(ctx, runtime)
	if err != nil {
		return nil, fmt.Errorf("读取浏览器 Cookie: %w", err)
	}
	authorization, err := signer.Authorization(state)
	if err != nil {
		return nil, err
	}
	headers, err := runtime.ProtocolHeaders(ctx)
	if err != nil {
		return nil, err
	}
	for name, values := range rpc.Header {
		headers.Del(name)
		for _, value := range values {
			headers.Add(name, value)
		}
	}
	headers.Set("Authorization", authorization)
	return worker.sendOnPage(ctx, runtime, ProtectedRequest{URL: rpc.URL, Headers: headers, Body: rpc.Body})
}

// MergeSetCookieHeaders 把账户在页面之外取得的响应 Cookie 写入当前页面
func (worker *NativeWorker) MergeSetCookieHeaders(ctx context.Context, headers []string, requestURL string) error {
	return worker.current().MergeSetCookieHeaders(ctx, headers, requestURL)
}

// IsSpiderMonkey 报告当前 Worker 是否运行在进程内 SpiderMonkey 后端（非 Camoufox 浏览器后端）
func (worker *NativeWorker) IsSpiderMonkey() bool {
	return worker != nil && worker.camoufox == nil
}

// PageLoadedAt 返回 SpiderMonkey 后端当前页面载入完成的时刻，Camoufox 后端返回零值
func (worker *NativeWorker) PageLoadedAt() time.Time {
	if worker == nil || worker.camoufox != nil {
		return time.Time{}
	}
	if rt, ok := worker.current().(*goWAARuntime); ok {
		return rt.pageLoaded
	}
	return time.Time{}
}

// RotateSessionCookies 在 SpiderMonkey 后端以当前账户的页面身份与传输执行一次 RotateCookiesPage -> RotateCookies；Camoufox 后端由真实浏览器页面持有会话，直接返回空结果
func (worker *NativeWorker) RotateSessionCookies(ctx context.Context) (RotateCookiesResult, error) {
	if worker == nil || worker.camoufox != nil {
		return RotateCookiesResult{}, nil
	}
	if rt, ok := worker.current().(*goWAARuntime); ok {
		return rt.rotateSessionCookies(ctx)
	}
	return RotateCookiesResult{}, nil
}

// PageCatalog 返回账户当前页面载入时目录 RPC 的响应正文
func (worker *NativeWorker) PageCatalog() camoufoxnative.PageCatalog {
	return worker.current().PageCatalog()
}

// ProtocolHeaders 返回当前账户官网请求的动态公共头
func (worker *NativeWorker) ProtocolHeaders(ctx context.Context, _ string) (http.Header, error) {
	return worker.current().ProtocolHeaders(ctx)
}

// current 返回账户当前页面的 runtime
func (worker *NativeWorker) current() workerRuntime {
	worker.runtimeMu.RLock()
	defer worker.runtimeMu.RUnlock()
	return worker.runtime
}

func (worker *NativeWorker) waitClosingResponses(ctx context.Context) error {
	worker.runtimeMu.RLock()
	var closing []*nativeResponseBody
	for _, use := range worker.runtimeUses {
		for body := range use.responses {
			select {
			case <-body.closing:
			case <-body.ctx.Done():
			default:
				continue
			}
			closing = append(closing, body)
		}
	}
	worker.runtimeMu.RUnlock()
	// Closing responses must not consume a page alongside their replacements.
	// Keep genuinely live responses available for configured concurrency.
	for _, body := range closing {
		select {
		case <-body.startClose():
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}

// Reload 按官网冷启动重新载入账户页面，新页面就绪后切换：还没在旧页面上取 proof、上传附件或发送的请求在新页面上取 proof，已在旧页面或新开页面上取过 proof、上传附件或发送的请求在原页面上完成，原页面在其租约归还后关闭，新页面同时分给其他请求
func (worker *NativeWorker) Reload(ctx context.Context) error {
	worker.reloadMu.Lock()
	defer worker.reloadMu.Unlock()
	if err := worker.waitClosingResponses(ctx); err != nil {
		return err
	}
	previous := worker.current()
	next, err := previous.Reload(ctx)
	if err != nil || next == previous {
		return err
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, worker.discardRuntime(next))
	}
	worker.operationMu.Lock()
	worker.runtimeMu.Lock()
	if worker.stopping {
		worker.runtimeMu.Unlock()
		worker.operationMu.Unlock()
		return errors.Join(errors.New("WAA runtime 已关闭"), worker.discardRuntime(next))
	}
	worker.runtime = next
	worker.stateMu.Lock()
	worker.state.PageURL = next.State().PageURL
	worker.stateMu.Unlock()
	worker.runtimeMu.Unlock()
	worker.operationMu.Unlock()
	return worker.retirePages(previous)
}

func (worker *NativeWorker) discardRuntime(runtime workerRuntime) error {
	worker.closeMu.Lock()
	defer worker.closeMu.Unlock()
	err := runtime.Close()
	if err != nil {
		worker.runtimeMu.Lock()
		if worker.runtimeUses == nil {
			worker.runtimeUses = make(map[workerRuntime]*nativeRuntimeUse)
		}
		worker.runtimeUses[runtime] = &nativeRuntimeUse{retired: true}
		worker.runtimeMu.Unlock()
		if worker.stopping {
			worker.setPhase(WorkerClosing)
		}
	}
	return err
}

// State 返回账户 WAA runtime 状态
func (worker *NativeWorker) State() WorkerState {
	worker.stateMu.RLock()
	defer worker.stateMu.RUnlock()
	return worker.state
}

// Retire 让 Camoufox 后端的页面在后台离开并关闭浏览器；Close 仍等待真实收尾，SpiderMonkey 后端不做操作
func (worker *NativeWorker) Retire() {
	if runtime, ok := worker.current().(camoufoxRuntime); ok {
		runtime.Worker.Retire()
	}
}

// Close 关闭账户 WAA runtime
func (worker *NativeWorker) Close() (err error) {
	worker.closeMu.Lock()
	if attempt := worker.closing; attempt != nil {
		worker.closeMu.Unlock()
		<-attempt.done
		return attempt.err
	}
	worker.runtimeMu.Lock()
	if worker.State().Phase == WorkerClosed {
		worker.runtimeMu.Unlock()
		worker.closeMu.Unlock()
		return nil
	}
	attempt := &nativeCloseAttempt{done: make(chan struct{})}
	worker.closing = attempt
	worker.stopping = true
	bodies := make([]*nativeResponseBody, 0)
	leases := make(map[*AccountLease]bool)
	for _, use := range worker.runtimeUses {
		for body := range use.responses {
			bodies = append(bodies, body)
			if lease, ok := AccountLeaseFromContext(body.ctx); ok {
				leases[lease] = true
			}
		}
	}
	worker.runtimeMu.Unlock()
	pageWorkers.CompareAndDelete(worker.accountID, worker)
	worker.setPhase(WorkerClosing)
	worker.tabsMu.Lock()
	worker.readyPages.Store(-1)
	worker.onPage = nil
	if worker.openingCancel != nil {
		worker.openingCancel()
	}
	worker.notifyTabs()
	worker.waitOpeningLocked()
	runtimes := make(map[workerRuntime]bool, len(worker.tabs)+1)
	for _, tab := range worker.tabs {
		if tab.holder != nil {
			leases[tab.holder] = true
		}
		if runtime := tabRuntime(tab); runtime != nil {
			runtimes[runtime] = true
		}
	}
	worker.tabs = nil
	worker.tabsMu.Unlock()
	for lease := range leases {
		worker.closeHolds = append(worker.closeHolds, lease.Retain())
	}
	worker.runtimeMu.RLock()
	if worker.runtime != nil {
		runtimes[worker.runtime] = true
	}
	for runtime := range worker.runtimeUses {
		runtimes[runtime] = true
	}
	worker.runtimeMu.RUnlock()
	for _, body := range bodies {
		body.startClose()
	}
	// A response already entering retirement may need closeMu to finish its release.
	worker.closeMu.Unlock()
	for _, body := range bodies {
		<-body.done
	}
	worker.closeMu.Lock()
	defer worker.closeMu.Unlock()
	for _, body := range bodies {
		err = errors.Join(err, body.err)
	}
	var runtimeErr error
	for runtime := range runtimes {
		closeErr := runtime.Close()
		worker.runtimeMu.Lock()
		if closeErr != nil {
			err = errors.Join(err, closeErr)
			runtimeErr = errors.Join(runtimeErr, closeErr)
			if worker.runtimeUses == nil {
				worker.runtimeUses = make(map[workerRuntime]*nativeRuntimeUse)
			}
			if worker.runtimeUses[runtime] == nil {
				worker.runtimeUses[runtime] = &nativeRuntimeUse{}
			}
			worker.runtimeUses[runtime].retired = true
		} else {
			delete(worker.runtimeUses, runtime)
		}
		worker.runtimeMu.Unlock()
	}
	if runtimeErr == nil {
		for _, release := range worker.closeHolds {
			err = errors.Join(err, release())
		}
		worker.closeHolds = nil
	}
	if err == nil {
		worker.runtimeMu.Lock()
		clear(worker.runtimeUses)
		worker.runtimeMu.Unlock()
		worker.setPhase(WorkerClosed)
	}
	attempt.err = err
	worker.closing = nil
	close(attempt.done)
	return err
}

// setPhase 更新账户 WAA runtime 阶段，进入关闭后只接受 WorkerClosed
func (worker *NativeWorker) setPhase(phase WorkerPhase) {
	worker.stateMu.Lock()
	defer worker.stateMu.Unlock()
	if current := worker.state.Phase; (current == WorkerClosing || current == WorkerClosed) && phase != WorkerClosed {
		return
	}
	worker.state.Phase = phase
}
