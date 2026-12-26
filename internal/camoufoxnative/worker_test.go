package camoufoxnative

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofrs/flock"
	"github.com/gorilla/websocket"
)

func TestReloadFailureReleasesPageSetupAndClosesInvalidRuntime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, peer, commands := newBiDiTestClient(t)
		worker := &Worker{client: client, connection: client.connection, contextID: "old", selected: "old", page: "old-page", chromeCtxID: "chrome", chromeSubscribed: true, chromeBridgeReady: true, tabs: map[string]*tabUse{"old": {}}, chats: []*chatTab{{contextID: "old", page: "old-page"}}}
		worker.syncReadyPages()
		if worker.ReadyPages() != 1 {
			t.Fatal("initial page was not reported ready")
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- worker.Reload(ctx) }()
		setup := map[string]int{}
		for range 3 {
			command := requireBiDiTestCommand(t, commands)
			setup[command.Method]++
			result := map[string]any{}
			switch command.Method {
			case "session.subscribe":
				events, ok := command.Params["events"].([]any)
				if !ok || len(events) == 0 {
					t.Fatalf("missing subscription events: %+v", command)
				}
				result["subscription"] = "page-events"
			case "script.callFunction":
				if command.Params["functionDeclaration"] != chromeBridgeStartLoadFunction {
					t.Fatalf("unexpected load bridge setup: %+v", command)
				}
			case "script.addPreloadScript":
				result["script"] = "preload"
			default:
				t.Fatalf("unexpected setup: %+v", command)
			}
			writeBiDiTestMessage(t, peer, map[string]any{"type": "success", "id": command.ID, "result": result})
		}
		if setup["session.subscribe"] != 1 || setup["script.callFunction"] != 1 || setup["script.addPreloadScript"] != 1 {
			t.Fatal("page setup did not install its subscription, load bridge and preload")
		}
		navigate := requireBiDiTestCommand(t, commands)
		if navigate.Method != "browsingContext.navigate" || navigate.Params["url"] != aiStudioOrigin+"/prompts/new_chat?temporary=true" {
			t.Fatalf("new cold-start navigation = %+v", navigate)
		}
		if worker.ReadyPages() != 0 {
			t.Fatal("in-place reload advertised the resetting tab")
		}
		cancel()
		removed := map[string]bool{}
		for range 2 {
			command := requireBiDiTestCommand(t, commands)
			removed[command.Method] = true
			if command.Method == "script.callFunction" && command.Params["functionDeclaration"] != chromeBridgeEndLoadFunction {
				t.Fatalf("cleanup did not release its load bridge: %+v", command)
			}
			writeBiDiTestMessage(t, peer, map[string]any{"type": "success", "id": command.ID, "result": map[string]any{}})
		}
		for _, method := range []string{"script.callFunction", "script.removePreloadScript"} {
			if !removed[method] {
				t.Fatalf("canceled page retained %s", method)
			}
		}
		unload := requireBiDiTestCommand(t, commands)
		if unload.Method == "script.evaluate" && unload.Params["expression"] == "window.__aistudioBridge?.destroy?.()" {
			writeBiDiTestMessage(t, peer, map[string]any{"type": "success", "id": unload.ID, "result": map[string]any{}})
			unload = requireBiDiTestCommand(t, commands)
		}
		if unload.Method != "browsingContext.navigate" || unload.Params["context"] != "old" || unload.Params["url"] != "about:blank" {
			t.Fatalf("invalid runtime did not unload its page: %+v", unload)
		}
		writeBiDiTestMessage(t, peer, map[string]any{"type": "success", "id": unload.ID, "result": map[string]any{}})
		synctest.Wait()
		time.Sleep(pageUnloadDelay)
		end := requireBiDiTestCommand(t, commands)
		if end.Method != "session.end" {
			t.Fatalf("invalid in-place reload did not close the runtime: %+v", end)
		}
		writeBiDiTestMessage(t, peer, map[string]any{"type": "success", "id": end.ID, "result": map[string]any{}})
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("reload error = %v", err)
		}
		if !worker.closed || !worker.released || worker.page != "" || len(client.channels) != 0 || len(client.loads) != 0 {
			t.Fatal("failed reload retained page handles or load resources")
		}
		if worker.ReadyPages() != 0 {
			t.Fatal("closed worker advertised a ready tab")
		}
	})
}

func TestExtraChatTabIsClosedAfterResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, peer, commands := newBiDiTestClient(t)
		main := &chatTab{contextID: "main", page: "main-page"}
		extra := &chatTab{contextID: "extra", page: "extra-page", busy: true}
		worker := &Worker{client: client, contextID: "main", page: "main-page", chats: []*chatTab{main, extra}, tabs: map[string]*tabUse{"extra": {requests: 1}}}
		done := make(chan struct{})
		go func() { worker.releaseChat(extra, true); close(done) }()
		command := requireBiDiTestCommand(t, commands)
		if command.Method != "browsingContext.close" || command.Params["context"] != "extra" {
			t.Fatalf("extra chat was kept alive or the primary page was closed: %+v", command)
		}
		writeBiDiTestMessage(t, peer, map[string]any{"type": "success", "id": command.ID, "result": map[string]any{}})
		<-done
		if len(worker.chats) != 1 || worker.chats[0] != main || len(worker.tabs) != 0 || extra.resetting != nil {
			t.Fatal("completed extra tab retained an idle page or reset task")
		}
		requireNoBiDiTestCommand(t, commands)
	})
}

func TestExtraChatTabRemainsOwnedDuringFunctionContinuation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, _, commands := newBiDiTestClient(t)
		main := &chatTab{contextID: "main", page: "main-page"}
		extra := &chatTab{contextID: "extra", page: "extra-page", busy: true, awaitingFunctionUntil: time.Now().Add(time.Minute)}
		use := &tabUse{requests: 1}
		worker := &Worker{client: client, contextID: "main", chats: []*chatTab{main, extra}, tabs: map[string]*tabUse{"main": {}, "extra": use}}
		worker.releaseChat(extra, false)
		defer stopExtraTabTimer(extra)
		if len(worker.chats) != 2 || worker.chats[1] != extra || extra.busy || use.retired || use.requests != 0 || extra.idleCloseTimer == nil {
			t.Fatal("retired an extra tab before its function continuation window ended")
		}
		requireNoBiDiTestCommand(t, commands)
	})
}

func TestCloseDoesNotWaitForBusyProofLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, peer, commands := newBiDiTestClient(t)
		worker := &Worker{client: client, connection: client.connection, contextID: "page", page: "root", tabs: make(map[string]*tabUse)}
		channel, err := client.openChannel("unread-response")
		if err != nil {
			t.Fatal(err)
		}
		channel.push("unread-buffer")
		proofDone := make(chan error, 1)
		go func() { _, err := worker.Proof(t.Context(), "digest", "text"); proofDone <- err }()
		proof := requireBiDiTestCommand(t, commands)
		if proof.Method != "script.callFunction" {
			t.Fatalf("proof command = %+v", proof)
		}
		closed := make(chan error, 1)
		go func() { closed <- worker.Close() }()
		end := requireBiDiTestCommand(t, commands)
		if end.Method != "session.end" {
			t.Fatalf("close blocked behind proof: %+v", end)
		}
		writeBiDiTestMessage(t, peer, map[string]any{"type": "success", "id": end.ID, "result": map[string]any{}})
		if err := <-closed; err != nil {
			t.Fatal(err)
		}
		if err := <-proofDone; err == nil {
			t.Fatal("closed proof unexpectedly succeeded")
		}
		if len(client.pending) != 0 || !worker.released || channel.queue != nil {
			t.Fatal("Close retained pending commands")
		}
	})
}

func TestServiceClosedTabDoesNotAbandonWorker(t *testing.T) {
	worker := &Worker{closed: true}
	worker.openTabs.Store(1)
	worker.tabClosed()
	if worker.Abandoned() || worker.closedReason != nil || worker.retiring {
		t.Fatal("service shutdown was mistaken for a user closing the window")
	}
}

// Exercise the real page/reset/reload code over the offline BiDi transport.
// A page stops consuming a slot only when its close acknowledgement is sent.
type workerPageFixture struct {
	worker        *Worker
	peer          *websocket.Conn
	commands      <-chan bidiTestCommand
	live          map[string]bool
	peak          int
	created       int
	navigated     []string
	closeFailures map[string]int
}

func newWorkerPageFixture(t *testing.T) *workerPageFixture {
	t.Helper()
	client, peer, commands := newBiDiTestClient(t)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	worker := &Worker{
		client: client, connection: client.connection, ctx: ctx, cancel: cancel,
		contextID: "main", selected: "main", page: "main-page", options: Options{Model: "fixture", Headless: true},
		chats: []*chatTab{{contextID: "main", page: "main-page"}}, tabs: map[string]*tabUse{"main": {}},
		// Stub the OS tree stop. The peer controls parent exit independently of command replies.
		process: &browserProcess{treeStopped: true, done: make(chan struct{}), profile: t.TempDir(), command: &exec.Cmd{Process: &os.Process{Pid: -1}}},
	}
	worker.idle = time.AfterFunc(idleMinimizeDelay, worker.minimizeMemory)
	t.Cleanup(func() {
		if worker.idle != nil {
			worker.idle.Stop()
		}
	})
	return &workerPageFixture{worker: worker, peer: peer, commands: commands, live: map[string]bool{"main": true}, peak: 1, closeFailures: make(map[string]int)}
}

// Hold a real tab reference until the test lets the background task finish.
// Reload observes the reset signal, not a particular page initialization command.
func (fixture *workerPageFixture) holdChatReset(t *testing.T) (*chatTab, func()) {
	t.Helper()
	worker := fixture.worker
	ctx := t.Context()
	tab, err := worker.acquireChat(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	reset, resume := make(chan struct{}), make(chan struct{})
	worker.mu.Lock()
	use := worker.tabs[tab.contextID]
	tab.resetting, use.resetting = reset, reset
	worker.syncReadyPages()
	worker.mu.Unlock()
	worker.pending.Go(func() {
		select {
		case <-resume:
		case <-ctx.Done():
		}
		worker.releaseChat(tab, false)
		worker.mu.Lock()
		tab.resetting, use.resetting = nil, nil
		worker.syncReadyPages()
		close(reset)
		worker.notifyChats()
		worker.mu.Unlock()
	})
	return tab, func() { close(resume) }
}

func (fixture *workerPageFixture) reply(t *testing.T, command bidiTestCommand) {
	t.Helper()
	result := map[string]any{}
	switch command.Method {
	case "browsingContext.create":
		fixture.created++
		id := fmt.Sprintf("new-%d", fixture.created)
		fixture.live[id] = true
		fixture.peak = max(fixture.peak, len(fixture.live))
		result["context"] = id
	case "browsingContext.close":
		id := command.Params["context"].(string)
		if fixture.closeFailures[id] > 0 {
			fixture.closeFailures[id]--
			writeBiDiTestMessage(t, fixture.peer, map[string]any{"type": "error", "id": command.ID, "error": "unknown error", "message": "fixture close failed"})
			return
		}
		if !fixture.live[id] {
			t.Errorf("closed an unowned page: %s", id)
		}
		delete(fixture.live, id)
	case "browsingContext.getTree":
		result["contexts"] = []any{map[string]any{"context": "chrome", "url": browserWindowURL}}
	case "browsingContext.navigate":
		id := command.Params["context"].(string)
		fixture.navigated = append(fixture.navigated, id)
		if command.Params["url"] == "about:blank" {
			break
		}
		headers := make(map[string]string)
		for _, name := range append([]string{"x-aistudio-visit-id"}, publicHeaderNames...) {
			headers[name] = "fixture"
		}
		for _, name := range pageCatalogRPCs {
			payload, err := json.Marshal(bridgeLoadEvent{RPC: name, BodyB64: "W10=", Headers: headers, Image: true})
			if err != nil {
				t.Fatal(err)
			}
			writeBiDiTestMessage(t, fixture.peer, map[string]any{"type": "event", "method": "script.message", "params": map[string]any{
				"channel": fixture.worker.chromeBridgeChID, "data": map[string]any{"type": "string", "value": "load|" + id + "|" + string(payload)},
			}})
		}
	case "script.addPreloadScript":
		result["script"] = "preload"
		arguments := command.Params["arguments"].([]any)
		channel := arguments[0].(map[string]any)["value"].(map[string]any)["channel"]
		writeBiDiTestMessage(t, fixture.peer, map[string]any{"type": "event", "method": "script.message",
			"params": map[string]any{"channel": channel, "data": map[string]any{"type": "object", "handle": "service"}}})
	case "script.evaluate", "script.callFunction":
		value := map[string]any{"type": "boolean", "value": true}
		if command.Params["expression"] == "location.href" {
			value = map[string]any{"type": "string", "value": aiStudioOrigin + "/prompts/new_chat"}
		}
		if command.Params["expression"] == dismissOverlaysExpression {
			value = map[string]any{"type": "string", "value": "[]"}
		}
		switch command.Params["functionDeclaration"] {
		case pointerTargetFunction:
			value = map[string]any{"type": "string", "value": `{"x":1,"y":1}`}
		case pageObjectFunction:
			value = map[string]any{"type": "object", "handle": "new-page"}
		case `page => page.key`:
			value = map[string]any{"type": "string", "value": "snapshot"}
		}
		result = map[string]any{"type": "success", "result": value}
	case "browser.close":
		close(fixture.worker.process.done)
		clear(fixture.live)
	case "session.end":
		clear(fixture.live)
	case "session.subscribe":
		result["subscription"] = fmt.Sprintf("subscription-%d", command.ID)
	case "session.unsubscribe", "network.removeDataCollector", "script.removePreloadScript", "script.disown", "input.performActions":
	default:
		t.Fatalf("unexpected page fixture command: %+v", command)
	}
	writeBiDiTestMessage(t, fixture.peer, map[string]any{"type": "success", "id": command.ID, "result": result})
}

func (fixture *workerPageFixture) drain(t *testing.T) {
	t.Helper()
	for {
		synctest.Wait()
		select {
		case command := <-fixture.commands:
			if command.err != nil {
				t.Fatal(command.err)
			}
			fixture.reply(t, command)
		default:
			return
		}
	}
}

func TestCloseDoesNotRearmIdleMemoryTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		boosted := make(chan func(), 1)
		go func() {
			unboost, err := worker.boostFrames(t.Context())
			if err != nil {
				t.Error(err)
			}
			boosted <- unboost
		}()
		fixture.drain(t)
		unboost := <-boosted
		if unboost == nil {
			t.Fatal("frame boost failed")
		}
		late := func() { t.Error("timer fired after shutdown") }
		worker.settle = time.AfterFunc(time.Minute, late)
		worker.unboostAfter(late, time.Minute)
		closed := make(chan error, 1)
		go func() { closed <- worker.Close() }()
		unload := requireBiDiTestCommand(t, fixture.commands)
		if unload.Method != "browsingContext.navigate" || unload.Params["context"] != "main" || unload.Params["url"] != "about:blank" {
			t.Fatalf("close did not unload its page: %+v", unload)
		}
		fixture.reply(t, unload)
		synctest.Wait()
		time.Sleep(pageUnloadDelay)
		end := requireBiDiTestCommand(t, fixture.commands)
		if end.Method != "browser.close" {
			t.Fatalf("close command = %+v", end)
		}
		fixture.reply(t, end)
		if err := <-closed; err != nil {
			t.Fatal(err)
		}
		unboost()
		unboost()
		worker.unboostAfter(late, time.Minute)
		worker.minimizeMemory()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if worker.idle != nil || worker.settle != nil || worker.unboostTimers != nil || worker.frameBoosts != 0 {
			t.Fatal("late frame cleanup rearmed a closed worker's memory timer")
		}
	})
}

func TestReloadWaitsForAsyncChatResetBeforeBudgetReuse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		tab, finishReset := fixture.holdChatReset(t)
		use := worker.tabs[tab.contextID]
		reloaded, reused := make(chan error, 1), make(chan error, 1)
		go func() {
			err := worker.Reload(t.Context())
			reloaded <- err
			if err == nil {
				// The caller can give the extra opening to account B on return.
				_, err = worker.client.command(t.Context(), "browsingContext.create", map[string]any{"type": "tab", "background": true})
			}
			reused <- err
		}()
		requireNoBiDiTestCommand(t, fixture.commands)
		if len(reloaded) != 0 || len(reused) != 0 || fixture.created != 0 || !tab.busy || use.requests != 1 {
			t.Errorf("Reload reused its budget before reset completed: live=%d peak=%d created=%d", len(fixture.live), fixture.peak, fixture.created)
		}
		finishReset()
		fixture.drain(t)
		if err := <-reloaded; err != nil {
			t.Fatal(err)
		}
		if err := <-reused; err != nil {
			t.Fatal(err)
		}
		worker.pending.Wait()
		if fixture.peak > 2 || fixture.created != 1 || len(fixture.live) != 2 || !fixture.live["main"] || len(fixture.navigated) != 1 || fixture.navigated[0] != "main" {
			t.Fatalf("reset/reload exceeded maxActive=2 or replaced an idle page: peak=%d live=%v navigated=%v", fixture.peak, fixture.live, fixture.navigated)
		}
		if tab.busy || tab.resetting != nil || worker.tabs["main"] != use || use.requests != 0 || use.resetting != nil {
			t.Fatal("reloading the original page did not release its reset reference")
		}
	})
}

func TestRetiredTabCloseRetainsOwnershipAndCanRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		use := &tabUse{requests: 1, retired: true}
		worker.tabs["old"] = use
		fixture.live["old"] = true
		fixture.closeFailures["old"] = 1
		finished := make(chan struct{})
		go func() { worker.finishRequest("old"); close(finished) }()
		closing := requireBiDiTestCommand(t, fixture.commands)
		if closing.Method != "browsingContext.close" || closing.Params["context"] != "old" {
			t.Fatalf("retired close = %+v", closing)
		}
		if worker.tabs["old"] != use || use.requests != 0 {
			t.Error("retired page lost ownership before physical close")
		}
		joined := make(chan error, 1)
		go func() { joined <- worker.closeTab("old") }()
		requireNoBiDiTestCommand(t, fixture.commands)
		if len(joined) != 0 {
			t.Error("concurrent close did not join the pending acknowledgement")
		}
		fixture.reply(t, closing)
		<-finished
		if err := <-joined; err == nil {
			t.Error("concurrent close lost the shared close failure")
		}
		if worker.tabs["old"] != use || !fixture.live["old"] {
			t.Error("failed close lost the still-live retired page")
		}
		retried := make(chan error, 1)
		go func() { retried <- worker.closeTab("old") }()
		closing = requireBiDiTestCommand(t, fixture.commands)
		if worker.tabs["old"] != use {
			t.Error("retry did not retain the original page ownership")
		}
		fixture.reply(t, closing)
		if err := <-retried; err != nil || worker.tabs["old"] != nil || fixture.live["old"] {
			t.Fatalf("retired retry = %v, uses=%v live=%v", err, worker.tabs, fixture.live)
		}
		if err := worker.closeTab("old"); err != nil {
			t.Fatal(err)
		}
		requireNoBiDiTestCommand(t, fixture.commands)
	})
}

func TestReloadCancellationKeepsPendingResetOwned(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		tab, finishReset := fixture.holdChatReset(t)
		use, reset := worker.tabs[tab.contextID], tab.resetting
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		reloaded := make(chan error, 1)
		go func() { reloaded <- worker.Reload(ctx) }()
		requireNoBiDiTestCommand(t, fixture.commands)
		cancel()
		synctest.Wait()
		select {
		case err := <-reloaded:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled reload = %v", err)
			}
		default:
			t.Fatal("Reload did not cancel its cleanup wait")
		}
		if worker.tabs["main"] != use || use.requests != 1 || !tab.busy || reset == nil || tab.resetting != reset || use.resetting != reset || fixture.created != 0 {
			t.Fatal("canceled Reload abandoned its reset or opened another page")
		}
		finishReset()
		worker.pending.Wait()
		requireNoBiDiTestCommand(t, fixture.commands)
		if tab.busy || tab.resetting != nil || use.resetting != nil || worker.tabs["main"] != use || use.requests != 0 || len(fixture.live) != 1 || !fixture.live["main"] {
			t.Fatal("reset failed to finish after Reload canceled its wait")
		}
	})
}

func TestReloadWaitsForRetiredResetClose(t *testing.T) {
	for _, failClose := range []bool{false, true} {
		t.Run(fmt.Sprintf("close-error=%t", failClose), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				fixture := newWorkerPageFixture(t)
				worker := fixture.worker
				tab, err := worker.acquireChat(t.Context(), "")
				if err != nil {
					t.Fatal(err)
				}
				worker.releaseChat(tab, true)
				reset := requireBiDiTestCommand(t, fixture.commands)
				resetDone := tab.resetting
				opened := make(chan string, 1)
				go func() {
					id, err := worker.createTab(t.Context())
					if err != nil {
						t.Error(err)
					}
					opened <- id
				}()
				fixture.reply(t, requireBiDiTestCommand(t, fixture.commands))
				id := <-opened
				// A reload that began with a live response may already have switched.
				if err := worker.switchTab(id, loadedPage{page: "replacement"}); err != nil {
					t.Fatal(err)
				}
				reloaded := make(chan error, 1)
				go func() { reloaded <- worker.Reload(t.Context()) }()
				fixture.drain(t)
				if len(reloaded) != 0 {
					t.Error("Reload forgot a reset on a retired chat no longer in worker.chats")
				}
				fixture.reply(t, reset)
				var closing bidiTestCommand
				for {
					closing = requireBiDiTestCommand(t, fixture.commands)
					if closing.Method == "browsingContext.close" {
						break
					}
					fixture.reply(t, closing)
				}
				if closing.Params["context"] != "main" || worker.tabs["main"] == nil {
					t.Error("retired reset lost its page before the close acknowledgement")
				}
				select {
				case <-resetDone:
					t.Error("reset completion was published before retired close completed")
				default:
				}
				if failClose {
					fixture.closeFailures["main"] = 1
					fixture.reply(t, closing)
					closing = requireBiDiTestCommand(t, fixture.commands)
					if closing.Method != "browsingContext.close" || closing.Params["context"] != "main" || worker.tabs["main"] == nil {
						t.Fatalf("Reload did not retry the retained page: %+v", closing)
					}
				}
				if len(reloaded) != 0 {
					t.Error("Reload released its extra slot while retired close was blocked")
				}
				fixture.reply(t, closing)
				fixture.drain(t)
				if err := <-reloaded; err != nil {
					t.Fatal(err)
				}
				worker.pending.Wait()
				if len(fixture.live) != 1 || !fixture.live[id] || worker.tabs["main"] != nil {
					t.Fatalf("retired reset was not completely released: live=%v uses=%v", fixture.live, worker.tabs)
				}
			})
		})
	}
}

func TestReloadReportsRetiredCloseFailureBeforeOpening(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		worker.tabs["old"] = &tabUse{retired: true}
		fixture.live["old"] = true
		fixture.closeFailures["old"] = 1
		reloaded := make(chan error, 1)
		go func() { reloaded <- worker.Reload(t.Context()) }()
		fixture.drain(t)
		if err := <-reloaded; err == nil {
			t.Error("Reload hid the retired close failure from its budget owner")
		}
		if fixture.created != 0 || len(fixture.navigated) != 0 || worker.tabs["old"] == nil || !fixture.live["old"] {
			t.Fatalf("failed cleanup allowed a reload or lost its slot: created=%d navigated=%v uses=%v live=%v", fixture.created, fixture.navigated, worker.tabs, fixture.live)
		}
		go func() { reloaded <- worker.Reload(t.Context()) }()
		fixture.drain(t)
		if err := <-reloaded; err != nil || len(fixture.live) != 1 {
			t.Fatalf("Reload could not retry retained cleanup: %v live=%v", err, fixture.live)
		}
	})
}

func TestReloadKeepsLiveResponseWithoutWaitingForIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		worker.useTab("main")
		reloaded := make(chan error, 1)
		go func() { reloaded <- worker.Reload(t.Context()) }()
		fixture.drain(t)
		select {
		case err := <-reloaded:
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("Reload waited for a live response instead of keeping its old page")
		}
		if len(fixture.live) != 2 || !worker.tabs["main"].retired || worker.tabs["main"].requests != 1 {
			t.Fatal("Reload did not retain the live original page")
		}
		finished := make(chan struct{})
		go func() { worker.finishRequest("main"); close(finished) }()
		fixture.drain(t)
		<-finished
		if len(fixture.live) != 1 || fixture.live["main"] {
			t.Fatal("last old response did not physically close only its own page")
		}
	})
}

func TestFunctionContinuationRejectsUnavailableTabs(t *testing.T) {
	body := []byte(`[null,[[[[null,"task"]],"user"],[[[null,"call"]],"model"],[[[null,"result"]],"user"]]]`)
	contents, err := generateContents(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"ready", "busy", "unsent", "retired", "resetting", "closed", "unowned"} {
		t.Run(state, func(t *testing.T) {
			tab := &chatTab{contextID: "main", contents: append([]json.RawMessage(nil), contents[:1]...)}
			use := &tabUse{}
			worker := &Worker{contextID: "main", chats: []*chatTab{tab}, tabs: map[string]*tabUse{"main": use}}
			switch state {
			case "busy":
				tab.busy = true
			case "unsent":
				tab.unsent = true
			case "retired":
				use.retired = true
			case "resetting":
				use.resetting = make(chan struct{})
			case "closed":
				worker.closed = true
			case "unowned":
				delete(worker.tabs, "main")
			}
			ready := state == "ready"
			if worker.ContinuesFunctionCall(body) != ready {
				t.Fatal("function continuation ignored tab lifecycle state")
			}
			acquired, err := worker.acquireFunctionChat(contents)
			if ready {
				if err != nil || acquired != tab || !tab.busy || use.requests != 1 {
					t.Fatalf("function chat was not leased: %v", err)
				}
				worker.releaseChat(tab, false)
				if tab.busy || use.requests != 0 || len(worker.chats) != 1 {
					t.Fatal("primary function chat was not reusable")
				}
			} else if err == nil || acquired != nil {
				t.Fatal("function result acquired an unavailable tab")
			}
		})
	}
}

func TestCloseUnloadsRetiredTabsBeforeSessionEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		worker.tabs["retired"] = &tabUse{retired: true, requests: 1}
		fixture.live["retired"] = true
		closed := make(chan error, 1)
		go func() { closed <- worker.Close() }()
		unloaded := map[string]bool{}
		for range 2 {
			command := requireBiDiTestCommand(t, fixture.commands)
			if command.Method != "browsingContext.navigate" || command.Params["url"] != "about:blank" || command.Params["wait"] != "complete" {
				t.Fatalf("close did not unload a tracked page: %+v", command)
			}
			unloaded[command.Params["context"].(string)] = true
			fixture.reply(t, command)
		}
		requireNoBiDiTestCommand(t, fixture.commands)
		time.Sleep(pageUnloadDelay)
		end := requireBiDiTestCommand(t, fixture.commands)
		if end.Method != "browser.close" || !unloaded["main"] || !unloaded["retired"] {
			t.Fatalf("tracked pages were not unloaded before browser close: %+v", end)
		}
		fixture.reply(t, end)
		if err := <-closed; err != nil || !worker.released || len(worker.tabs) != 0 || worker.idle != nil {
			t.Fatalf("unload prevented final cleanup: %v", err)
		}
		if cmd := <-fixture.commands; cmd.err == nil || !worker.process.cleanShutdown {
			t.Fatalf("confirmed graceful exit did not close the transport directly: %+v", cmd)
		}
	})
}

func TestCloseUnloadTimeoutStillReleasesWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		start := time.Now()
		closed := make(chan error, 1)
		go func() { closed <- fixture.worker.Close() }()
		command := requireBiDiTestCommand(t, fixture.commands)
		if command.Method != "browsingContext.navigate" {
			t.Fatalf("unload command = %+v", command)
		}
		<-fixture.worker.client.done
		close(fixture.worker.process.done)
		if err := <-closed; err != nil || !fixture.worker.released || len(fixture.worker.tabs) != 0 {
			t.Fatalf("timed out unload did not clean up: %v", err)
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second+pageUnloadDelay+gracefulBrowserExitTimeout || fixture.worker.process.cleanShutdown {
			t.Fatalf("stalled graceful close exceeded its budget or reported clean exit: %v", elapsed)
		}
	})
}

func TestRetireCloseJoinsBackgroundBeforeRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		worker.pending.Add(1)
		worker.Retire()
		closed := make(chan error, 1)
		go func() { closed <- worker.Close() }()
		unload := requireBiDiTestCommand(t, fixture.commands)
		if unload.Method != "browsingContext.navigate" || unload.Params["url"] != "about:blank" {
			t.Fatalf("retirement did not unload its owned page: %+v", unload)
		}
		fixture.reply(t, unload)
		synctest.Wait()
		time.Sleep(pageUnloadDelay)
		end := requireBiDiTestCommand(t, fixture.commands)
		if end.Method != "session.end" {
			t.Fatalf("retirement did not end its session: %+v", end)
		}
		fixture.reply(t, end)
		synctest.Wait()
		if len(closed) != 0 || worker.released {
			t.Error("Close released a retired Worker before background activity ended")
		}
		close(worker.process.done)
		worker.pending.Done()
		if err := <-closed; err != nil || !worker.released || len(worker.tabs) != 0 {
			t.Fatalf("retired Close did not finish cleanup: %v", err)
		}
		if err := WaitRetired(); err != nil {
			t.Fatal(err)
		}
		if _, retained := retiringCaches.Load(worker); retained {
			t.Fatal("successful no-cache retirement retained ownership")
		}
	})
}

func TestCloseFallsBackWhenBrowserCloseDoesNotExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		worker.chats, worker.tabs = nil, nil
		closed := make(chan error, 1)
		go func() { closed <- worker.Close() }()
		cmd := requireBiDiTestCommand(t, fixture.commands)
		if cmd.Method != "browser.close" {
			t.Fatalf("graceful close command = %+v", cmd)
		}
		// Acknowledge the command but leave the synthetic parent running.
		writeBiDiTestMessage(t, fixture.peer, map[string]any{"type": "success", "id": cmd.ID, "result": map[string]any{}})
		requireNoBiDiTestCommand(t, fixture.commands)
		start := time.Now()
		end := <-fixture.commands
		if end.Method != "session.end" || time.Since(start) != gracefulBrowserExitTimeout {
			t.Fatalf("fallback after %s: %+v", time.Since(start), end)
		}
		fixture.reply(t, end)
		<-worker.client.done
		close(worker.process.done)
		if err := <-closed; err != nil || !worker.released || worker.process.cleanShutdown {
			t.Fatalf("fallback did not finish forced cleanup: %v", err)
		}
	})
}

func TestAbortDisconnectsWithoutSessionShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		closed := make(chan error, 1)
		go func() { closed <- worker.abort() }()
		if cmd := <-fixture.commands; cmd.err == nil {
			t.Fatalf("startup abort sent a shutdown command: %+v", cmd)
		}
		close(worker.process.done)
		if err := <-closed; err != nil || !worker.released || worker.process.cleanShutdown || worker.idle != nil {
			t.Fatalf("abort did not release the worker: %v", err)
		}
	})
}

func TestRetireRetriesPrivateProfileAfterCacheHandoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		profile, cache := t.TempDir(), t.TempDir()
		lock := flock.New(filepath.Join(cache, ".lock"))
		if err := lock.Lock(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = lock.Unlock() })
		if err := os.Mkdir(filepath.Join(profile, "startupCache"), 0o700); err != nil {
			t.Fatal(err)
		}
		// RemoveAll rejects a final dot. All accesses still refer to this test's directory.
		process := &browserProcess{profile: profile + string(os.PathSeparator) + ".", cacheDirectory: cache, done: make(chan struct{})}
		if err := process.close(time.Second, func(context.Context, *browserProcess) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("missing parent exit: %v", err)
		}
		worker := &Worker{process: process, options: Options{CacheDirectory: cache}, cacheLock: lock}
		t.Cleanup(func() { retiringCaches.Delete(worker); retiringCaches.Delete(cache) })
		worker.Retire()
		synctest.Wait()
		time.Sleep(browserProcessCloseTimeout)
		synctest.Wait()
		retiring.Wait()
		next := flock.New(lock.Path())
		t.Cleanup(func() { _ = next.Unlock() })
		if acquired, err := next.TryLock(); err != nil || acquired || process.terminated() || worker.released {
			t.Fatalf("cache handed off before the parent was reaped: %t, %v", acquired, err)
		}
		close(process.done)
		if err := WaitRetired(); err == nil || !process.terminated() || process.closed || worker.released {
			t.Fatalf("profile removal failure was not retryable: %v", err)
		}
		if retry, _ := retiringCaches.Load(worker); retry != worker {
			t.Fatal("private profile retry lost its owner after handoff")
		}
		if acquired, err := next.TryLock(); err != nil || !acquired {
			t.Fatalf("cache held after confirmed termination: %t, %v", acquired, err)
		}
		marker := filepath.Join(cache, profileStartupDirectoryName, "new-owner")
		if err := os.WriteFile(marker, []byte("new"), 0o600); err != nil {
			t.Fatal(err)
		}
		successor := &Worker{cacheLock: next, options: Options{CacheDirectory: cache}}
		retiringCaches.Store(cache, successor)
		process.profile = profile
		worker.Retire()
		retiring.Wait()
		if owner, _ := retiringCaches.Load(cache); owner != successor || !next.Locked() || !worker.released {
			t.Fatal("private cleanup changed the new owner's retirement or lock")
		}
		if data, err := os.ReadFile(marker); err != nil || string(data) != "new" {
			t.Fatalf("retry overwrote the successor's cache: %q, %v", data, err)
		}
		if _, err := os.Stat(profile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retry left its private profile: %v", err)
		}
	})
}

func TestSharedWorkerRetriesOnlyItsOwnTabsAndKeepsCacheLocked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fixture := newWorkerPageFixture(t)
		worker := fixture.worker
		host := &browserHost{key: sharedHostKey{accountsRoot: t.TempDir()}, refCount: 2, process: worker.process, client: worker.client, connection: worker.connection}
		worker.host, worker.userContextID = host, firstStableUserContext
		worker.cacheLock = flock.New(filepath.Join(t.TempDir(), ".lock"))
		if err := worker.cacheLock.Lock(); err != nil {
			t.Fatal(err)
		}
		lock := worker.cacheLock
		t.Cleanup(func() { _ = lock.Unlock(); retiringCaches.Delete(worker) })
		fixture.live["other-account"] = true
		fixture.closeFailures["main"] = 1
		closed := make(chan error, 1)
		go func() { closed <- worker.Close() }()
		unload := requireBiDiTestCommand(t, fixture.commands)
		if unload.Method != "browsingContext.navigate" || unload.Params["context"] != "main" {
			t.Fatalf("unload crossed account boundary: %+v", unload)
		}
		fixture.reply(t, unload)
		time.Sleep(pageUnloadDelay)
		firstClose := requireBiDiTestCommand(t, fixture.commands)
		if firstClose.Method != "browsingContext.close" || firstClose.Params["context"] != "main" {
			t.Fatalf("close crossed account boundary: %+v", firstClose)
		}
		fixture.reply(t, firstClose)
		if err := <-closed; err == nil || host.refCount != 2 || !lock.Locked() || worker.released || !fixture.live["main"] {
			t.Fatalf("failed close lost resource ownership: %v", err)
		}
		go func() { closed <- worker.Close() }()
		secondClose := requireBiDiTestCommand(t, fixture.commands)
		if secondClose.Method != "browsingContext.close" || secondClose.Params["context"] != "main" {
			t.Fatalf("retry did not keep the same scope: %+v", secondClose)
		}
		fixture.reply(t, secondClose)
		lookup := requireBiDiTestCommand(t, fixture.commands)
		if lookup.Method != "browsingContext.getTree" || lookup.Params["moz:scope"] != "chrome" {
			t.Fatalf("cleanup did not find a live chrome context: %+v", lookup)
		}
		fixture.reply(t, lookup)
		for _, expected := range []string{"const ucid = 10", "delete(10)"} {
			cleanup := requireBiDiTestCommand(t, fixture.commands)
			if expr, _ := cleanup.Params["expression"].(string); cleanup.Method != "script.evaluate" || !strings.Contains(expr, expected) {
				t.Fatalf("cleanup did not target the retiring container: %+v", cleanup)
			}
			fixture.reply(t, cleanup)
		}
		if err := <-closed; err != nil || host.refCount != 1 || lock.Locked() || !worker.released || fixture.live["main"] || !fixture.live["other-account"] || !host.alive() {
			t.Fatalf("close released too much or too little: %v", err)
		}
		requireNoBiDiTestCommand(t, fixture.commands)
	})
}

func TestSharedWorkerDoesNotUseAnotherWindowsBridge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, _, commands := newBiDiTestClient(t)
		worker := &Worker{client: client, host: &browserHost{client: client, chromeCtxID: "other-account"}}
		if _, err := worker.ensureChromeChannel(t.Context()); err == nil {
			t.Fatal("unbound worker used another account's chrome context")
		}
		requireNoBiDiTestCommand(t, commands)
	})
}
