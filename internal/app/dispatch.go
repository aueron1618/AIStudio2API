package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
)

// dispatchQueue 按到达先后协调取号请求，可用账户重叠的同条件请求按 FIFO 取用共同账户
// mu 保护 waiters 切片及各 waiter 的 selection、starting 与 demand 字段
type dispatchQueue struct {
	mu      sync.Mutex
	pool    *aistudio.AccountPool
	waiters []*dispatchWaiter
}

// dispatchWaiter 表示一个正在取号的请求，wake 为缓冲 1 的唤醒通道以合并重复信号
type dispatchWaiter struct {
	ctx       context.Context
	selection aistudio.AccountSelection
	wake      chan struct{}
	// starting 表示请求已取得账户、正在等它的 Worker 启动，排在后面的请求不必等它
	starting bool
	// demand 是判断请求此刻能用哪些账户的条件，修改时整体替换（受 queue.mu 保护）
	demand *dispatchDemand
}

// dispatchDemand 是一个取号请求当前的账户条件，建立后只读
type dispatchDemand struct {
	ctx       context.Context
	selection aistudio.AccountSelection
	// failed 是 Worker 启动失败、本请求不再使用的账户
	failed map[string]struct{}
	// cooled 是本请求已等待冷却恢复的时长
	cooled time.Duration
}

func newDispatchQueue(pool *aistudio.AccountPool) *dispatchQueue {
	return &dispatchQueue{pool: pool}
}

// dispatchKey 返回可互相替代的请求共用的条件键
func dispatchKey(selection aistudio.AccountSelection) string {
	return strings.Join([]string{
		selection.ModelID, selection.ModelAccessScope, selection.Method, selection.Capability, selection.ResourceID,
		strconv.FormatBool(selection.PlaygroundOnly), string(selection.Channel), strconv.FormatBool(selection.IgnoreQuotaCooldown),
		strconv.FormatBool(selection.AllowedAccountIDs != nil && len(selection.AllowedAccountIDs) == 0),
	}, "\x00")
}

// join captures admission context while preserving arrival order across live binding updates.
func (queue *dispatchQueue) join(ctx context.Context, selection aistudio.AccountSelection) *dispatchWaiter {
	selection.AllowedAccountIDs = slices.Clone(selection.AllowedAccountIDs)
	waiter := &dispatchWaiter{
		ctx: ctx, selection: selection, wake: make(chan struct{}, 1),
		demand: &dispatchDemand{ctx: ctx, selection: selection},
	}
	queue.mu.Lock()
	defer queue.mu.Unlock()
	queue.waiters = append(queue.waiters, waiter)
	return waiter
}

// turn reserves overlapping accounts for earlier equivalent requests using one live policy snapshot.
func (queue *dispatchQueue) turn(waiter *dispatchWaiter, selection aistudio.AccountSelection) (map[string]struct{}, bool) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	selection.AllowedAccountIDs = slices.Clone(selection.AllowedAccountIDs)
	waiter.selection = selection
	return queue.turnLocked(waiter, queue.selectionSnapshot())
}

func (queue *dispatchQueue) turnLocked(waiter *dispatchWaiter, scope func(*dispatchWaiter) aistudio.AccountSelection) (map[string]struct{}, bool) {
	selection := scope(waiter)
	key, accounts := dispatchKey(selection), dispatchAccounts(selection)
	var reserved map[string]struct{}
	for _, ahead := range queue.waiters {
		if ahead == waiter {
			break
		}
		if ahead.starting || ahead.ctx.Err() != nil {
			continue
		}
		selection := scope(ahead)
		aheadAccounts := dispatchAccounts(selection)
		if dispatchKey(selection) != key || !accountsOverlap(aheadAccounts, accounts) {
			continue
		}
		if aheadAccounts == nil {
			return nil, false
		}
		if reserved == nil {
			reserved = make(map[string]struct{})
		}
		for _, accountID := range aheadAccounts {
			reserved[accountID] = struct{}{}
		}
	}
	if len(reserved) > 0 && accounts != nil && !slices.ContainsFunc(accounts, func(accountID string) bool {
		_, taken := reserved[accountID]
		return !taken
	}) {
		return nil, false
	}
	return reserved, true
}

// update 修改请求的账户条件
func (queue *dispatchQueue) update(waiter *dispatchWaiter, change func(*dispatchDemand)) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	demand := *waiter.demand
	change(&demand)
	waiter.demand = &demand
	waiter.selection = demand.selection
}

// demands 返回请求自己与排在它前面、条件相同、未在等 Worker 启动且账户范围重叠的请求的账户条件
func (queue *dispatchQueue) demands(waiter *dispatchWaiter) (own *dispatchDemand, ahead []*dispatchDemand) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	scope := queue.selectionSnapshot()
	selection := scope(waiter)
	clone := func(other *dispatchWaiter, selection aistudio.AccountSelection) *dispatchDemand {
		demand := *other.demand
		demand.selection = selection
		return &demand
	}
	for _, other := range queue.waiters {
		if other == waiter {
			break
		}
		otherSelection := scope(other)
		if !other.starting && other.ctx.Err() == nil && dispatchKey(otherSelection) == dispatchKey(selection) && accountsOverlap(dispatchAccounts(otherSelection), dispatchAccounts(selection)) {
			ahead = append(ahead, clone(other, otherSelection))
		}
	}
	return clone(waiter, selection), ahead
}

// turn 返回请求这一轮要让给前面请求的账户；ok 为 false 表示它此刻能用的账户都要先让给前面的请求
// usable 返回一个请求此刻能用的账户，请求自己没有能用的账户时不排队
func (queue *dispatchQueue) turnUsable(waiter *dispatchWaiter, usable func(*dispatchDemand) []string) (reserved map[string]struct{}, ok bool) {
	own, ahead := queue.demands(waiter)
	if len(ahead) == 0 {
		return nil, true
	}
	free := usable(own)
	if len(free) == 0 {
		return nil, true
	}
	reserved = make(map[string]struct{})
	for _, demand := range ahead {
		for _, accountID := range usable(demand) {
			reserved[accountID] = struct{}{}
		}
		if free = excludeAccountIDs(free, reserved); len(free) == 0 {
			return nil, false
		}
	}
	return reserved, true
}

func dispatchAccounts(selection aistudio.AccountSelection) []string {
	if selection.AccountID != "" {
		if selection.AllowedAccountIDs != nil && !slices.Contains(selection.AllowedAccountIDs, selection.AccountID) {
			return []string{}
		}
		return []string{selection.AccountID}
	}
	return selection.AllowedAccountIDs
}

// accountsOverlap 判断两组可用账户是否有共同的账户，nil 表示全部账户
func accountsOverlap(left, right []string) bool {
	switch {
	case left == nil:
		return right == nil || len(right) > 0
	case right == nil:
		return len(left) > 0
	}
	return slices.ContainsFunc(left, func(accountID string) bool { return slices.Contains(right, accountID) })
}

// setStarting 记录请求是否在等 Worker 启动并唤醒随之轮到取号的请求
func (queue *dispatchQueue) setStarting(waiter *dispatchWaiter, starting bool) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	waiter.starting = starting
	queue.wakeHeadsLocked()
}

// leave 移除请求并唤醒随之轮到取号的请求
func (queue *dispatchQueue) leave(waiter *dispatchWaiter) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	queue.waiters = slices.DeleteFunc(queue.waiters, func(other *dispatchWaiter) bool { return other == waiter })
	queue.wakeHeadsLocked()
}

// wakeHeads 在账户或 Worker 状态变化后唤醒全部轮到取号的请求
func (queue *dispatchQueue) wakeHeads() {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	queue.wakeHeadsLocked()
}

func (queue *dispatchQueue) selectionSnapshot() func(*dispatchWaiter) aistudio.AccountSelection {
	scope := queue.pool.ScopedSelectionSnapshot()
	return func(waiter *dispatchWaiter) aistudio.AccountSelection {
		return scope(waiter.ctx, waiter.selection)
	}
}

// wakeHeadsLocked wakes requests with unreserved accounts without reordering their live scopes.
func (queue *dispatchQueue) wakeHeadsLocked() {
	if len(queue.waiters) == 0 {
		return
	}
	scope := queue.selectionSnapshot()
	// Accumulate earlier claims in one pass using the same live scope snapshot.
	type claim struct {
		anyAccount bool
		reserved   map[string]struct{}
	}
	claims := make(map[string]*claim)
	for _, waiter := range queue.waiters {
		if waiter.starting || waiter.ctx.Err() != nil {
			continue
		}
		selection := scope(waiter)
		key, accounts := dispatchKey(selection), dispatchAccounts(selection)
		ahead := claims[key]
		if ahead == nil {
			ahead = &claim{}
			claims[key] = ahead
		}
		switch {
		case accounts != nil && len(accounts) == 0:
			waiter.signal()
		case ahead.anyAccount:
		case accounts == nil:
			waiter.signal()
			ahead.anyAccount = true
		default:
			if slices.ContainsFunc(accounts, func(accountID string) bool {
				_, taken := ahead.reserved[accountID]
				return !taken
			}) {
				waiter.signal()
			}
			if ahead.reserved == nil {
				ahead.reserved = make(map[string]struct{}, len(accounts))
			}
			for _, accountID := range accounts {
				ahead.reserved[accountID] = struct{}{}
			}
		}
	}
}

func (waiter *dispatchWaiter) signal() {
	select {
	case waiter.wake <- struct{}{}:
	default:
	}
}
