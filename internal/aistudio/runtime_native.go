package aistudio

import (
	"bytes"
	"context"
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
// reloadMu 串行化重载；operationMu 串行化主页面界面操作；closeMu 串行化关闭、退役与重载发布。
// runtimeMu 保护 runtime 和流式请求生命周期；tabsMu 保护页面分配、回调及后台新开页。
type NativeWorker struct {
	accountID   string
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
	// tabsMu 保护 tabs（首项为主页面，其余为并发按需新开页与待租约归还的退役页）及 onPage
	tabsMu sync.Mutex
	tabs   []*pageTab
	// onPage 保存等待页面就绪的租约回调，租约取得页面时执行并移除，租约归还时清理
	onPage map[*AccountLease][]func(context.Context, workerRuntime)
	// readyPages 是 SpiderMonkey 后端当前未退役的可用页面数（0 表示仅主页面，-1 表示已关闭），供选号路径无锁读取
	readyPages atomic.Int32
	// Opening state is protected by tabsMu. Reload pauses new opens while joining the old one.
	openingDone   chan struct{}
	openingCancel context.CancelFunc
	openingPaused bool
	spare         atomic.Bool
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

// PageModel 返回 Camoufox 当前页面选中的模型短名（不含 models/ 前缀）
func (runtime camoufoxRuntime) PageModel() string {
	return runtime.Worker.State().PageModel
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

type functionContinuer interface {
	ContinuesFunctionCall([]byte) bool
}

// functionContentsContinuer 按已归一化的轮次指纹列表判断页面最后一轮是否为请求所回应的函数调用
type functionContentsContinuer interface {
	ContinuesFunctionCallContents([]json.RawMessage) bool
}

// materializeProtectedBody 把可能分段的受保护请求正文拼为连续字节切片，并返回 proof 字段偏移
func materializeProtectedBody(request ProtectedRequest) ([]byte, int) {
	if len(request.BodyParts) == 0 {
		return request.Body, request.ProofAt
	}
	total := 0
	for _, seg := range request.BodyParts {
		total += len(seg)
	}
	body := make([]byte, 0, total)
	proofAt := request.ProofAt
	for i, seg := range request.BodyParts {
		if i == request.ProofPart {
			proofAt = len(body)
		}
		body = append(body, seg...)
	}
	return body, proofAt
}

func (request ProtectedRequest) validProofPlaceholder() bool {
	if len(request.BodyParts) > 0 {
		return request.ProofPart >= 0 && request.ProofPart < len(request.BodyParts) && string(request.BodyParts[request.ProofPart]) == "null"
	}
	at := request.ProofAt
	return at >= 0 && at <= len(request.Body)-len("null") && string(request.Body[at:at+len("null")]) == "null"
}

// skipFunctionTabKey 标记请求在函数调用标签页不可用后改走非界面取 proof 路径
type skipFunctionTabKey struct{}

// pageGeneratorFor runs typed, attachment, or matching function-result turns in the leased page without replacing reusable proofs.
func pageGeneratorFor(ctx context.Context, runtime workerRuntime, request ProtectedRequest) (pageGenerator, bool) {
	generator, ok := runtime.(pageGenerator)
	if !ok || request.Proof != "" || !strings.HasSuffix(request.URL, "/GenerateContent") {
		return nil, false
	}
	meta := request.bodyMeta()
	if meta == nil {
		return nil, false
	}
	if meta.HasLastUserPrompt {
		return generator, true
	}
	if meta.HasFunctionResult {
		if ctx.Value(skipFunctionTabKey{}) != nil {
			return nil, false
		}
		if continuer, ok := runtime.(functionContentsContinuer); ok && len(meta.Contents) > 0 {
			return generator, continuer.ContinuesFunctionCallContents(meta.Contents)
		}
		if continuer, ok := runtime.(functionContinuer); ok {
			body, _ := materializeProtectedBody(request)
			return generator, continuer.ContinuesFunctionCall(body)
		}
		return nil, false
	}
	return generator, meta.LastUserAttachments > 0
}

// missingFunctionTab 判断请求本应在 Camoufox 函数调用标签页由页面取 proof，但该标签页已不可用
func missingFunctionTab(runtime workerRuntime, request ProtectedRequest) bool {
	if !strings.HasSuffix(request.URL, "/GenerateContent") {
		return false
	}
	if _, ok := runtime.(pageGenerator); !ok {
		return false
	}
	_, byContents := runtime.(functionContentsContinuer)
	_, byBody := runtime.(functionContinuer)
	if !byContents && !byBody {
		return false
	}
	meta := request.bodyMeta()
	return meta != nil && meta.HasFunctionResult
}

// resultSubmitter 是像官网用户一样在函数调用块中粘贴函数结果并点击提交后取 proof 的 workerRuntime
type resultSubmitter interface {
	SubmitProof(ctx context.Context, digest, result string, rounds int) (string, error)
}

// Prepare 生成 fresh proof（已带 Proof 时沿用），正文原样返回并在发送时于 ProofAt/ProofPart 写入 proof
// 在页面界面运行的 GenerateContent 由页面应用自行取 proof，此处仅返回公共协议头
func (worker *NativeWorker) Prepare(ctx context.Context, request ProtectedRequest) (PreparedProtectedRequest, error) {
	if err := worker.waitClosingResponses(ctx); err != nil {
		return PreparedProtectedRequest{}, err
	}
	if !request.validProofPlaceholder() {
		return PreparedProtectedRequest{}, fmt.Errorf("受保护请求缺少 WAA proof 占位")
	}
	request.Meta = request.bodyMeta()
	runtime := worker.pageForRPC(ctx)
	_, generateOnPage := pageGeneratorFor(ctx, runtime, request)
	proof, page := request.Proof, request.PagePrompt
	var headers http.Header
	var err error
	if proof == "" && !generateOnPage {
		gesture := ctx
		if !strings.HasSuffix(request.URL, "/GenerateTitle") {
			gesture = context.WithValue(ctx, userGestureKey{}, true)
		}
		_, rerun := ctx.Value(pageRerunKey{}).(int)
		generate := strings.HasSuffix(request.URL, "/GenerateContent")
		assistantGen := strings.HasSuffix(request.URL, "/StreamRunAgentTask") || strings.HasSuffix(request.URL, "/CodeAssistantOffline")
		meta := request.bodyMeta()
		result, submit := "", false
		if generate && request.PagePrompt == "" && !rerun && meta != nil {
			result, submit = meta.FunctionResult, meta.HasFunctionResult
		}
		runBody := request.Body
		if assistantGen {
			runBody = nil
		}
		proof, page, headers, err = worker.proofAndHeaders(withBodyMeta(gesture, meta), proofDigest(request), request.PagePrompt, runBody, (generate && (request.PagePrompt != "" || rerun)) || (assistantGen && request.PagePrompt != ""), result, submit)
	} else {
		headers, err = runtime.ProtocolHeaders(ctx)
	}
	if err != nil {
		return PreparedProtectedRequest{}, err
	}
	return PreparedProtectedRequest{Body: request.Body, BodyParts: request.BodyParts, ProofAt: request.ProofAt, ProofPart: request.ProofPart, Headers: headers, Proof: proof, PagePrompt: page}, nil
}

// pageRunner 是按 GenerateContent 正文点击 Run 或 Rerun 后取 proof 的 workerRuntime，返回 proof 与粘贴进页面的提示词
type pageRunner interface {
	RunProof(ctx context.Context, digest, prompt string, body []byte) (string, string, error)
}

// proofAndHeaders 在锁定页面后为 digest 生成 fresh proof 并取公共协议头
// run 为真时粘贴提示词并点击 Run；submit 为真时在函数调用块中粘贴 result 并点击提交；否则仅同步提示词
// 返回 proof、页面输入框实际提示词与协议头，非取消失败时将 Worker 阶段置为 WorkerFailed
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
		rounds := 1
		if meta := bodyMetaFrom(ctx); meta != nil {
			rounds = meta.SubmitRounds
		}
		proof, err = submitter.SubmitProof(ctx, digest, result, rounds)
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

// marshalWAAArray 将 wire 编码为与 json.Marshal 相同的 JSON 数组
// field 为 1-based 的 WAA proof 字段号（占位值为 nil），返回编码正文与该 null 起始字节偏移
func marshalWAAArray(wire []any, field int) ([]byte, int, error) {
	buffer := make([]byte, 0, estimateWAAJSON(wire))
	buffer = append(buffer, '[')
	at := 0
	for index, item := range wire {
		if index > 0 {
			buffer = append(buffer, ',')
		}
		if index == field-1 {
			at = len(buffer)
		}
		var err error
		buffer, err = appendWAAJSONValue(buffer, item)
		if err != nil {
			return nil, 0, err
		}
	}
	buffer = append(buffer, ']')
	return buffer, at, nil
}

// protectedBody 是发往上游的受保护请求正文
// 单块模式在 data 第 at 字节起的 null 处替换 proof；分段模式替换 parts[proofPart] 并零拷贝流式写出
type protectedBody struct {
	data      []byte
	at        int
	parts     [][]byte
	proofPart int
	proof     []byte
}

// newProtectedBody 返回在 data 第 at 字节起的 null 处写入 proof 的正文，proof 为空时原样发送
func newProtectedBody(data []byte, at int, proof string) protectedBody {
	if proof == "" {
		return protectedBody{data: data}
	}
	encoded, _ := json.Marshal(proof)
	return protectedBody{data: data, at: at, proof: encoded}
}

// newProtectedBodyFromRequest 按 ProtectedRequest 构造单块或零拷贝分段发送正文
func newProtectedBodyFromRequest(request ProtectedRequest) protectedBody {
	if len(request.BodyParts) == 0 {
		return newProtectedBody(request.Body, request.ProofAt, request.Proof)
	}
	var encoded []byte
	if request.Proof != "" {
		encoded, _ = json.Marshal(request.Proof)
	}
	return protectedBody{parts: request.BodyParts, proofPart: request.ProofPart, proof: encoded}
}

// Len 返回发送的正文字节数
func (body protectedBody) Len() int {
	if len(body.parts) > 0 {
		total := 0
		for i, seg := range body.parts {
			if body.proof != nil && i == body.proofPart {
				total += len(body.proof)
			} else {
				total += len(seg)
			}
		}
		return total
	}
	if body.proof == nil {
		return len(body.data)
	}
	return len(body.data) - len("null") + len(body.proof)
}

type partsReader struct {
	parts     [][]byte
	proofPart int
	proof     []byte
	idx       int
	off       int
}

func (r *partsReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	total := 0
	for len(p) > 0 && r.idx < len(r.parts) {
		seg := r.parts[r.idx]
		if r.proof != nil && r.idx == r.proofPart {
			seg = r.proof
		}
		if r.off >= len(seg) {
			r.idx++
			r.off = 0
			continue
		}
		n := copy(p, seg[r.off:])
		r.off += n
		total += n
		p = p[n:]
		if r.off >= len(seg) {
			r.idx++
			r.off = 0
		}
	}
	if total == 0 {
		return 0, io.EOF
	}
	return total, nil
}

// Reader 依次读出正文的各段并在 proof 位写入 proof，不复制正文
func (body protectedBody) Reader() io.Reader {
	if len(body.parts) > 0 {
		return &partsReader{parts: body.parts, proofPart: body.proofPart, proof: body.proof}
	}
	if body.proof == nil {
		return bytes.NewReader(body.data)
	}
	return io.MultiReader(bytes.NewReader(body.data[:body.at]), bytes.NewReader(body.proof), bytes.NewReader(body.data[body.at+len("null"):]))
}

// Bytes 返回写入 proof 后的完整正文
func (body protectedBody) Bytes() []byte {
	if len(body.parts) > 0 {
		out := make([]byte, 0, body.Len())
		for i, seg := range body.parts {
			if body.proof != nil && i == body.proofPart {
				out = append(out, body.proof...)
			} else {
				out = append(out, seg...)
			}
		}
		return out
	}
	if body.proof == nil {
		return body.data
	}
	return slices.Concat(body.data[:body.at], body.proof, body.data[body.at+len("null"):])
}

// pageCountTokensDelayMin 与 pageCountTokensDelaySpan 定义 GenerateContent 后伴随 CountTokens 的发出时延
// 实际在 [1970, 2150) ms 内抽样
const (
	pageCountTokensDelayMin  = 1970 * time.Millisecond
	pageCountTokensDelaySpan = 180 * time.Millisecond
)

func pageCountTokensDelay() time.Duration {
	return pageCountTokensDelayMin + rand.N(pageCountTokensDelaySpan)
}

// pageSubmitCountDelay 是提交函数结果后伴随 CountTokens 的最短时延，实际在 [1800, 1950) ms 内抽样
// 官网在粘贴结果约 2.25 s 后统计，页面粘贴后约 0.35 s 发出 GenerateContent
const pageSubmitCountDelay = 1800 * time.Millisecond

// SendProtected 经账户 WAA runtime 流式发送已准备的请求，响应带实际写入的 proof
// Camoufox 后端未带 proof 的 GenerateContent 在页面界面运行，请求头、proof 与随后的 CountTokens 由页面应用产生
// 其余 GenerateContent 发出 pageCountTokensDelay 后由 runtime 以相同请求头统计页面提示词的 token
func (worker *NativeWorker) SendProtected(ctx context.Context, request ProtectedRequest) (*RPCResponse, error) {
	if err := worker.waitClosingResponses(ctx); err != nil {
		return nil, err
	}
	if request.Proof != "" && !request.validProofPlaceholder() {
		return nil, fmt.Errorf("受保护请求缺少 WAA proof 占位")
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
	request.Meta = request.bodyMeta()
	if lease, ok := AccountLeaseFromContext(ctx); ok {
		ctx = worker.reportSent(ctx, lease)
	}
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
	response, err := runtime.SendProtected(withBodyMeta(ctx, request.Meta), request.URL, headers, newProtectedBodyFromRequest(request))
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

// reportSent 让 ctx 中的受保护请求发完时调用 lease.Sent：SpiderMonkey 为 HTTP/2 正文写完，Camoufox 为页面已发出请求
func (worker *NativeWorker) reportSent(ctx context.Context, lease *AccountLease) context.Context {
	if worker.camoufox == nil {
		return withRequestSent(ctx, lease.Sent)
	}
	onSent := camoufoxnative.ProtectedSent(ctx)
	return camoufoxnative.WithProtectedSent(ctx, func() {
		if onSent != nil {
			onSent()
		}
		lease.Sent()
	})
}

// generate 在页面界面运行 GenerateContent，proof 绑定 request.Digest 或 request.Prompt 的 SHA-256
// 发出前按界面步骤上报请求阶段，发出后触发 ProtectedSent 回调并上报等待响应头
func (worker *NativeWorker) generate(ctx context.Context, generator pageGenerator, request ProtectedRequest) (*RPCResponse, error) {
	if !request.validProofPlaceholder() {
		return nil, fmt.Errorf("受保护请求缺少 WAA proof 占位")
	}
	digest := proofDigest(request)
	var result string
	var contents []json.RawMessage
	if meta := request.bodyMeta(); meta != nil {
		result = meta.FunctionResult
		contents = meta.Contents
	}
	body, proofAt := materializeProtectedBody(request)
	worker.setPhase(WorkerBusy)
	response, err := generator.Generate(ctx, camoufoxnative.GenerateTurn{
		Body: body, Contents: contents, ProofStart: proofAt, ProofEnd: proofAt + len("null"), Digest: digest, Result: result,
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

// countTokensBody 按 GenerateContent 构造伴随 CountTokens 正文与发出时延
// 带页面提示词时统计该提示词，提交函数结果时统计最后两轮（函数调用与结果），其余情况返回 false
func countTokensBody(generate ProtectedRequest) ([]byte, time.Duration, bool) {
	meta := generate.bodyMeta()
	if meta == nil || meta.Model == "" {
		return nil, 0, false
	}
	if generate.PagePrompt != "" {
		body, err := json.Marshal([]any{meta.Model, []any{[]any{[]any{[]any{nil, generate.PagePrompt}}, "user"}}})
		return body, pageCountTokensDelay(), err == nil
	}
	if !meta.HasFunctionResult || len(meta.FunctionCountBody) == 0 {
		return nil, 0, false
	}
	return meta.FunctionCountBody, pageSubmitCountDelay + rand.N(150*time.Millisecond), true
}

// storageStateProvider 由进程内 runtime 实现，直接返回结构化的 StorageState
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

// SendPageRPC 在当前页面中发出一次 MakerSuite RPC，Cookie 由页面附带
// 请求头合并页面公共协议头与 rpc.Header，并以页面当前 Cookie 生成 Authorization 签名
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
	return worker.sendOnPage(ctx, runtime, ProtectedRequest{URL: rpc.URL, Headers: headers, Body: rpc.Body, BodyParts: rpc.BodyParts})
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

// RotateSessionCookies 在 SpiderMonkey 后端以当前页面身份与传输执行 RotateCookiesPage -> RotateCookies
// Camoufox 后端由真实浏览器维护会话，直接返回零值
func (worker *NativeWorker) RotateSessionCookies(ctx context.Context) (RotateCookiesResult, error) {
	if worker == nil || worker.camoufox != nil {
		return RotateCookiesResult{}, nil
	}
	if rt, ok := worker.current().(*goWAARuntime); ok {
		return rt.rotateSessionCookies(ctx)
	}
	return RotateCookiesResult{}, nil
}

// TakeReceivedCookies 取走 SpiderMonkey 页面收到而尚未写回账户的 Cookie，Camoufox 后端没有
func (worker *NativeWorker) TakeReceivedCookies() []CookieBatch {
	if rt, ok := worker.current().(*goWAARuntime); ok {
		return rt.session.takeReceived()
	}
	return nil
}

// pageModelProvider 返回页面当前选中的模型短名（不含 models/ 前缀）
type pageModelProvider interface {
	PageModel() string
}

// PageModel 返回账户当前页面选中的模型短名（不含 models/ 前缀），未知时返回空串
func (worker *NativeWorker) PageModel() string {
	if worker == nil {
		return ""
	}
	if provider, ok := worker.current().(pageModelProvider); ok {
		return provider.PageModel()
	}
	return ""
}

// PageCatalog 返回账户当前页面载入时目录 RPC 的响应正文
func (worker *NativeWorker) PageCatalog() camoufoxnative.PageCatalog {
	return worker.current().PageCatalog()
}

// ProtocolHeaders 返回当前账户官网请求的动态公共头
func (worker *NativeWorker) ProtocolHeaders(ctx context.Context, _ string) (http.Header, error) {
	return worker.current().ProtocolHeaders(ctx)
}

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

// Reload 按官网冷启动重新载入账户页面并在就绪后切换主 runtime
// 已绑定旧页或额外页的在途请求在原页完成并于租约归还后关闭，新请求立即使用新页面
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
	worker.closeMu.Lock()
	worker.tabsMu.Lock()
	worker.runtimeMu.RLock()
	stopping := worker.stopping
	worker.runtimeMu.RUnlock()
	if stopping {
		worker.tabsMu.Unlock()
		worker.closeMu.Unlock()
		worker.operationMu.Unlock()
		return errors.Join(errors.New("WAA runtime 已关闭"), worker.discardRuntime(next))
	}
	worker.openingPaused = true
	if worker.openingCancel != nil {
		worker.openingCancel()
	}
	worker.waitOpeningLocked()
	worker.openingPaused, worker.openErr = false, nil
	worker.notifyTabs()
	if err := ctx.Err(); err != nil {
		worker.tabsMu.Unlock()
		worker.closeMu.Unlock()
		worker.operationMu.Unlock()
		return errors.Join(err, worker.discardRuntime(next))
	}
	worker.runtimeMu.Lock()
	worker.runtime = next
	worker.stateMu.Lock()
	worker.state.PageURL = next.State().PageURL
	worker.stateMu.Unlock()
	worker.runtimeMu.Unlock()
	closing := worker.retirePagesLocked(previous)
	worker.tabsMu.Unlock()
	worker.operationMu.Unlock()
	defer worker.closeMu.Unlock()
	for _, runtime := range closing {
		err = errors.Join(err, worker.retireRuntime(runtime))
	}
	return err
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
// 有头窗口已被用户关掉或浏览器没有回应而结束时阶段为 WorkerFailed
func (worker *NativeWorker) State() WorkerState {
	worker.stateMu.RLock()
	state := worker.state
	worker.stateMu.RUnlock()
	if worker.camoufox != nil && (state.Phase == WorkerReady || state.Phase == WorkerBusy) && worker.camoufox.Abandoned() {
		state.Phase = WorkerFailed
	}
	return state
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
		tab.stopIdle()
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
