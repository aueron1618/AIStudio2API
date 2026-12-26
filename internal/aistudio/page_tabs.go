package aistudio

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// pageTab 是账户 WAA Worker 的一个页面，其全部字段由 NativeWorker.tabsMu 保护
// holder 为当前占用的请求租约，extra 为 nil 时表示主页面
// used 为 holder 在主页面上取 proof 或发送请求时绑定的 Worker 页面
// retired 表示重载后等待 holder 结束再关闭，不再分配；退役主页面让出主位置，holder 仍在 used 上完成
// freed 为最近一次空出（归还租约或新开完成）的时刻，未使用过的主页面为零值
// idle 在页面空闲满 extraPageIdle 后关闭它，主页面与常备页为 nil
type pageTab struct {
	holder  *AccountLease
	extra   *extraPage
	used    workerRuntime
	retired bool
	freed   time.Time
	idle    *time.Timer
}

// extraPageIdle 是多开的页面空闲多久后关闭
var extraPageIdle = 30 * time.Minute

// stopIdle 停止页面的空闲关闭计时
func (tab *pageTab) stopIdle() {
	if tab.idle != nil {
		tab.idle.Stop()
	}
}

type pageModelKey struct{}

// ContextWithPageModel 返回携带规范化请求模型的上下文，按需新开标签页时直接以该模型载入
func ContextWithPageModel(ctx context.Context, modelID string) context.Context {
	modelID = strings.TrimPrefix(strings.TrimSpace(modelID), "models/")
	if modelID == "" {
		return ctx
	}
	return context.WithValue(ctx, pageModelKey{}, modelID)
}

// HasIdlePage 无锁判断账户当前可用页面数是否大于 activeLeases，已关闭时返回 false
func (worker *NativeWorker) HasIdlePage(activeLeases int) bool {
	ready := int(worker.readyPages.Load())
	if ready < 0 {
		return false
	}
	if worker.camoufox != nil {
		return worker.camoufox.ReadyPages() > activeLeases
	}
	if ready == 0 {
		ready = 1
	}
	return ready > activeLeases
}

// OpeningPage 无锁判断账户是否正在后台新开页面
func (worker *NativeWorker) OpeningPage() bool {
	if worker.camoufox != nil {
		return worker.camoufox.OpeningPage()
	}
	return worker.spare.Load()
}

// syncReadyPages 按当前未退役页面数更新 readyPages；调用方持有 tabsMu，内部会读 stateMu.RLock
func (worker *NativeWorker) syncReadyPages() {
	if phase := worker.State().Phase; phase == WorkerClosing || phase == WorkerClosed {
		worker.readyPages.Store(-1)
		return
	}
	ready := 0
	for _, tab := range worker.tabs {
		if !tab.retired {
			ready++
		}
	}
	worker.readyPages.Store(int32(ready))
}

// extraPage 是账户并发时按需打开的另一个官网页面，operationMu 串行化该页面的界面操作
type extraPage struct {
	runtime     workerRuntime
	operationMu sync.Mutex
}

// tabOpener 是能像用户新开一个标签页一样载入另一个官网页面的 workerRuntime
type tabOpener interface {
	openTab(ctx context.Context) (workerRuntime, error)
}

// openTab 像新开标签页一样载入官网新对话页：与本页共用 Cookie、出口、页面存储与页面缓存
// sessionStorage 窗口 ID 与页面状态独立；ctx 携带 pageModelKey 时以该模型打开，否则按偏好选模型
func (runtime *goWAARuntime) openTab(ctx context.Context) (workerRuntime, error) {
	options := runtime.options
	options.StartupProgress, options.PageReady = nil, nil
	if model, _ := ctx.Value(pageModelKey{}).(string); strings.TrimSpace(model) != "" {
		options.Model = strings.TrimPrefix(strings.TrimSpace(model), "models/")
	} else {
		options.Model = ""
	}
	next, fingerprint, err := pageRuntime(options, runtime.client, runtime.session, runtime.pageCache)
	if err != nil {
		return nil, err
	}
	next.storage = runtime.storage
	if err := next.open(ctx, fingerprint); err != nil {
		return nil, err
	}
	return next, nil
}

// leaseActive 在 lease.operation 锁内判断租约是否仍未归还
func leaseActive(lease *AccountLease) bool {
	lease.operation.Lock()
	defer lease.operation.Unlock()
	return !lease.released
}

// ensureTabsLocked 在第一次使用页面列表时放入主页面，调用方持有 tabsMu
func (worker *NativeWorker) ensureTabsLocked() {
	if len(worker.tabs) == 0 {
		worker.tabs = []*pageTab{{}}
		worker.syncReadyPages()
	}
}

// assignTabLocked 将空闲页面分给 lease 并登记归还时的处理，调用方持有 tabsMu
func (worker *NativeWorker) assignTabLocked(lease *AccountLease, tab *pageTab) {
	if tab.holder == lease {
		return
	}
	tab.holder, tab.used = lease, nil
	lease.AfterRelease(func() {
		worker.tabsMu.Lock()
		if tab.holder == lease {
			tab.freed = time.Now()
			if tab.idle != nil {
				tab.idle.Reset(extraPageIdle)
			}
			worker.notifyTabs()
		}
		worker.tabsMu.Unlock()
	})
}

// popOnPageLocked 取出并清除 lease 登记的页面就绪回调，调用方持有 tabsMu
func (worker *NativeWorker) popOnPageLocked(lease *AccountLease) []func(context.Context, workerRuntime) {
	callbacks := worker.onPage[lease]
	if len(callbacks) > 0 {
		delete(worker.onPage, lease)
	}
	return callbacks
}

// runOnPage 在不持有 tabsMu 时按登记顺序在 tab 的页面上执行回调
func (worker *NativeWorker) runOnPage(ctx context.Context, tab *pageTab, callbacks []func(context.Context, workerRuntime)) {
	if len(callbacks) == 0 {
		return
	}
	page := worker.tabPage(tab)
	for _, run := range callbacks {
		run(ctx, page)
	}
}

// usePage 返回 ctx 中请求使用的页面
// 同一租约始终使用同一页面；有空闲页面时用空出最早的一个
// 都在使用中时在后台再载入一个页面，已有页面空出与新页面载入完成先到哪个用哪个，新开失败且没有页面空出时返回失败原因
// Worker 关闭后不新开页面；没有租约或运行时不能新开页面时用主页面
func (worker *NativeWorker) usePage(ctx context.Context) (*pageTab, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if phase := worker.State().Phase; phase == WorkerClosing || phase == WorkerClosed {
		return nil, errors.New("WAA runtime 已关闭")
	}
	lease, ok := AccountLeaseFromContext(ctx)
	if ok && !leaseActive(lease) {
		return nil, errors.New("账户租约已归还")
	}
	if _, opens := worker.current().(tabOpener); !ok || !opens {
		return &pageTab{}, nil
	}
	worker.tabsMu.Lock()
	worker.ensureTabsLocked()
	waited := false
	for {
		if err := ctx.Err(); err != nil {
			worker.tabsMu.Unlock()
			return nil, err
		}
		if phase := worker.State().Phase; phase == WorkerClosing || phase == WorkerClosed {
			worker.tabsMu.Unlock()
			return nil, errors.New("WAA runtime 已关闭")
		}
		if !leaseActive(lease) {
			worker.tabsMu.Unlock()
			return nil, errors.New("账户租约已归还")
		}
		tab := worker.pageFor(lease)
		if tab != nil {
			worker.assignTabLocked(lease, tab)
			callbacks := worker.popOnPageLocked(lease)
			worker.tabsMu.Unlock()
			worker.runOnPage(ctx, tab, callbacks)
			return tab, nil
		}
		if waited && !worker.openingPaused && worker.openingDone == nil && worker.openErr != nil {
			err := worker.openErr
			worker.tabsMu.Unlock()
			return nil, err
		}
		if worker.openingDone == nil {
			worker.openPage(ctx, false, false)
		}
		if worker.tabsChanged == nil {
			worker.tabsChanged = make(chan struct{})
		}
		changed := worker.tabsChanged
		worker.tabsMu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		worker.tabsMu.Lock()
		waited = true
	}
}

// tryUsePage 非阻塞尝试取得当前请求的页面；有空闲页面时立即分配并返回 true，全部在用时启动后台新开页面并立即返回 false
func (worker *NativeWorker) tryUsePage(ctx context.Context) (*pageTab, bool) {
	if ctx.Err() != nil || worker.readyPages.Load() < 0 {
		return nil, false
	}
	lease, ok := AccountLeaseFromContext(ctx)
	if ok && !leaseActive(lease) {
		return nil, false
	}
	if _, opens := worker.current().(tabOpener); !ok || !opens {
		return &pageTab{}, true
	}
	worker.tabsMu.Lock()
	if phase := worker.State().Phase; phase == WorkerClosing || phase == WorkerClosed || ctx.Err() != nil || !leaseActive(lease) {
		worker.tabsMu.Unlock()
		return nil, false
	}
	worker.ensureTabsLocked()
	if tab := worker.pageFor(lease); tab != nil {
		worker.assignTabLocked(lease, tab)
		callbacks := worker.popOnPageLocked(lease)
		worker.tabsMu.Unlock()
		worker.runOnPage(ctx, tab, callbacks)
		return tab, true
	}
	if worker.openingDone == nil {
		worker.openPage(ctx, false, false)
	}
	worker.tabsMu.Unlock()
	return nil, false
}

// ensurePage 在全部页面都在使用中时立即启动后台新开页面，不占有页面也不等待
func (worker *NativeWorker) ensurePage(ctx context.Context) {
	lease, ok := AccountLeaseFromContext(ctx)
	if _, opens := worker.current().(tabOpener); !ok || !opens {
		return
	}
	worker.tabsMu.Lock()
	defer worker.tabsMu.Unlock()
	if phase := worker.State().Phase; phase == WorkerClosing || phase == WorkerClosed || ctx.Err() != nil || !leaseActive(lease) || worker.openingDone != nil {
		return
	}
	worker.ensureTabsLocked()
	if worker.pageFor(lease) != nil {
		return
	}
	worker.openPage(ctx, false, false)
}

// deferOnPage 登记租约取得实际页面后在 RunProof 之前执行的回调；租约已持有页面时立即执行，未取得页面便归还租约时自动清理
func (worker *NativeWorker) deferOnPage(ctx context.Context, lease *AccountLease, run func(context.Context, workerRuntime)) {
	worker.tabsMu.Lock()
	if phase := worker.State().Phase; phase == WorkerClosing || phase == WorkerClosed || ctx.Err() != nil || !leaseActive(lease) {
		worker.tabsMu.Unlock()
		return
	}
	if tab := worker.heldTabLocked(lease); tab != nil {
		page := worker.tabPageLocked(tab)
		worker.tabsMu.Unlock()
		run(ctx, page)
		return
	}
	if worker.onPage == nil {
		worker.onPage = make(map[*AccountLease][]func(context.Context, workerRuntime))
	}
	first := len(worker.onPage[lease]) == 0
	worker.onPage[lease] = append(worker.onPage[lease], run)
	worker.tabsMu.Unlock()
	if first {
		lease.AfterRelease(func() {
			worker.tabsMu.Lock()
			delete(worker.onPage, lease)
			worker.tabsMu.Unlock()
		})
	}
}

// pageForRPC 非阻塞返回发送页面伴随 RPC 所用的页面
// 依次取租约已持有页面、ctx 共享调用发起页，否则返回当前主页面
func (worker *NativeWorker) pageForRPC(ctx context.Context) workerRuntime {
	if lease, ok := AccountLeaseFromContext(ctx); ok {
		if page := worker.heldPage(lease); page != nil {
			return page
		}
	} else if page, ok := flightPageFromContext(ctx); ok {
		return page
	}
	return worker.current()
}

// heldPage 返回 lease 已持有的页面，没有时返回 nil
func (worker *NativeWorker) heldPage(lease *AccountLease) workerRuntime {
	worker.tabsMu.Lock()
	defer worker.tabsMu.Unlock()
	if tab := worker.heldTabLocked(lease); tab != nil {
		return worker.tabPageLocked(tab)
	}
	return nil
}

func (worker *NativeWorker) heldTabLocked(lease *AccountLease) *pageTab {
	for _, tab := range worker.tabs {
		if tab.holder == lease {
			return tab
		}
	}
	return nil
}

// notifyTabs 唤醒等待页面空出或新开结束的请求；调用方持有 tabsMu
func (worker *NativeWorker) notifyTabs() {
	if worker.tabsChanged != nil {
		close(worker.tabsChanged)
		worker.tabsChanged = nil
	}
}

// pageFor 返回 lease 正在使用的页面，没有时返回空出最早的未退役空闲页面，都在使用中时返回 nil；调用方持有 tabsMu
func (worker *NativeWorker) pageFor(lease *AccountLease) *pageTab {
	var free *pageTab
	for _, tab := range worker.tabs {
		if tab.holder == lease {
			return tab
		}
		if !tab.retired && (tab.holder == nil || !leaseActive(tab.holder)) && (free == nil || tab.freed.Before(free.freed)) {
			free = tab
		}
	}
	return free
}

// PreparePage 在账户的空闲页面少于 idle 个时于后台按 modelID 再开一页，留给之后的请求
// SpiderMonkey 的页面总数至多为单账户并发上限加 1，Camoufox 至多为单账户并发上限且不少于 2
// 只有一个启用账户时，SpiderMonkey 多开的第一页是常备页，不按空闲关闭
func (p *AccountPool) PreparePage(accountID string, modelID string, idle int) {
	worker := pageWorker(accountID)
	p.mu.Lock()
	account := p.byID[accountID]
	if worker == nil || account == nil {
		p.mu.Unlock()
		return
	}
	active, limit, enabled := account.active, p.perAccountConcurrency, 0
	for _, other := range p.accounts {
		if other.Config.Enabled {
			enabled++
		}
	}
	p.mu.Unlock()
	if worker.camoufox != nil {
		worker.camoufox.PreparePage(modelID, active+idle, max(limit, 2))
		return
	}
	worker.preparePage(ContextWithPageModel(context.Background(), modelID), active+idle, limit+1, enabled == 1)
}

// preparePage 在未退役页面少于 want 与 limit 且没有页面正在新开时于后台新开一页，standing 为真时多开的第一页不按空闲关闭
func (worker *NativeWorker) preparePage(ctx context.Context, want int, limit int, standing bool) {
	if _, opens := worker.current().(tabOpener); !opens {
		return
	}
	worker.tabsMu.Lock()
	defer worker.tabsMu.Unlock()
	worker.ensureTabsLocked()
	pages := 0
	for _, tab := range worker.tabs {
		if !tab.retired {
			pages++
		}
	}
	if phase := worker.State().Phase; worker.openingPaused || worker.openingDone != nil || pages >= min(want, limit) || phase == WorkerClosing || phase == WorkerClosed {
		return
	}
	worker.openPage(ctx, true, standing && pages == 1)
}

// openPage 在后台按 ctx 中的模型新开页面，完成后入队或记录 openErr 并唤醒等待方。
// spare 为真表示预开（失败记告警），standing 为真表示不按空闲关闭；调用方持有 tabsMu。
func (worker *NativeWorker) openPage(ctx context.Context, spare bool, standing bool) {
	opener, ok := worker.current().(tabOpener)
	if worker.openingPaused || worker.openingDone != nil || !ok {
		return
	}
	done := make(chan struct{})
	worker.openingDone, worker.openErr = done, nil
	opening, cancel := context.WithCancel(context.WithoutCancel(ctx))
	worker.openingCancel = cancel
	worker.spare.Store(true)
	go func() {
		var opened workerRuntime
		err := errors.New("WAA runtime 已关闭")
		if phase := worker.State().Phase; phase != WorkerClosing && phase != WorkerClosed {
			opened, err = opener.openTab(opening)
		}
		worker.tabsMu.Lock()
		defer worker.tabsMu.Unlock()
		if opening.Err() != nil {
			if opened != nil {
				worker.tabsMu.Unlock()
				closeErr := opened.Close()
				worker.tabsMu.Lock()
				if closeErr != nil {
					worker.tabs = append(worker.tabs, &pageTab{extra: &extraPage{runtime: opened}, retired: true})
					slog.Warn("关闭取消的页面失败", "account", worker.accountID, "error", closeErr)
				}
				opened = nil
			}
			err = nil
		}
		cancel()
		if err != nil && spare {
			slog.Warn("预先打开页面失败", "account", worker.accountID, "error", err)
		}
		worker.openingDone, worker.openErr = nil, err
		worker.openingCancel = nil
		worker.spare.Store(false)
		if err == nil && opened != nil {
			tab := &pageTab{extra: &extraPage{runtime: opened}, freed: time.Now()}
			if !standing {
				tab.idle = time.AfterFunc(extraPageIdle, func() { worker.dropTab(tab, true) })
			}
			worker.tabs = append(worker.tabs, tab)
			worker.syncReadyPages()
		}
		worker.notifyTabs()
		close(done)
	}()
}

// waitOpeningLocked joins tab setup without holding the lock it needs to finish.
func (worker *NativeWorker) waitOpeningLocked() {
	for worker.openingDone != nil {
		done := worker.openingDone
		worker.tabsMu.Unlock()
		<-done
		worker.tabsMu.Lock()
	}
}

// lockPage 取得页面界面操作锁，返回取 proof 用的 runtime 与解锁函数
// 额外页锁 extra.operationMu；主页面按 operationMu -> tabsMu -> runtimeMu 锁定并绑定非退役页的 used
func (worker *NativeWorker) lockPage(tab *pageTab) (workerRuntime, func()) {
	if tab.extra != nil {
		tab.extra.operationMu.Lock()
		return tab.extra.runtime, tab.extra.operationMu.Unlock
	}
	worker.operationMu.Lock()
	return worker.tabPage(tab), worker.operationMu.Unlock
}

// tabPage 返回请求发送所用的页面 runtime：额外页为其自身，主页面取已绑定的 used
// 主页面尚未绑定 used 时按 tabsMu -> runtimeMu 绑定当前主页面并返回
func (worker *NativeWorker) tabPage(tab *pageTab) workerRuntime {
	worker.tabsMu.Lock()
	defer worker.tabsMu.Unlock()
	return worker.tabPageLocked(tab)
}

func (worker *NativeWorker) tabPageLocked(tab *pageTab) workerRuntime {
	if tab.extra != nil {
		return tab.extra.runtime
	}
	if tab.used == nil {
		tab.used = worker.current()
	}
	return tab.used
}

// retirePagesLocked 在主页面切换后标记在用旧页，并返回可立即关闭的页面。
// 调用方持有 tabsMu，且进行中的后台建页已结束。
func (worker *NativeWorker) retirePagesLocked(previous workerRuntime) []workerRuntime {
	var closing []workerRuntime
	tabs := worker.tabs[:0]
	pinned := false
	for _, tab := range worker.tabs {
		active := tab.holder != nil && leaseActive(tab.holder)
		switch {
		case tab.extra == nil:
			if active && tab.used == previous {
				pinned = true
				tab.retired = true
				tab.holder.AfterRelease(func() { worker.dropTab(tab, false) })
			}
		case active:
			if !tab.retired {
				tab.retired = true
				tab.holder.AfterRelease(func() { worker.dropTab(tab, false) })
			}
		default:
			tab.stopIdle()
			closing = append(closing, tab.extra.runtime)
			continue
		}
		tabs = append(tabs, tab)
	}
	clear(worker.tabs[len(tabs):])
	worker.tabs = tabs
	if pinned {
		worker.tabs = append([]*pageTab{{freed: time.Now()}}, worker.tabs...)
	}
	worker.syncReadyPages()
	if !pinned {
		closing = append(closing, previous)
	}
	return closing
}

// dropTab 关闭页面并把它移出页面列表，unused 为真时跳过请求正在使用的页面。
func (worker *NativeWorker) dropTab(tab *pageTab, unused bool) {
	worker.closeMu.Lock()
	defer worker.closeMu.Unlock()
	worker.tabsMu.Lock()
	if unused && tab.holder != nil && leaseActive(tab.holder) {
		worker.tabsMu.Unlock()
		return
	}
	index := slices.Index(worker.tabs, tab)
	if index >= 0 {
		// An expired callback may have waited behind Close or a lease release.
		if remaining := extraPageIdle - time.Since(tab.freed); unused && remaining > 0 {
			if tab.idle != nil {
				tab.idle.Reset(remaining)
			}
			worker.tabsMu.Unlock()
			return
		}
		tab.stopIdle()
		worker.tabs = slices.Delete(worker.tabs, index, index+1)
		worker.syncReadyPages()
	}
	worker.tabsMu.Unlock()
	if index >= 0 {
		if err := worker.retireRuntime(tabRuntime(tab)); err != nil {
			slog.Warn("关闭多开或已替换的页面失败", "account", worker.accountID, "error", err)
		}
	}
}

// tabRuntime 返回退役页面的 runtime：新开的页面为它自己，主页面为 holder 使用的页面
func tabRuntime(tab *pageTab) workerRuntime {
	if tab.extra != nil {
		return tab.extra.runtime
	}
	return tab.used
}
