package camoufoxnative

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gofrs/flock"
)

func TestLoginResultKeepsExportOnCleanupFailure(t *testing.T) {
	loginErr := errors.New("login failed")
	closeErr := errors.New("tree cleanup failed")
	for _, test := range []struct {
		name  string
		err   error
		close error
	}{
		{"success", nil, nil},
		{"cleanup-warning", nil, closeErr},
		{"failure", loginErr, nil},
		{"failure-with-cleanup", loginErr, closeErr},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := LoginResult{StorageStateJSON: []byte(`{"cookies":[]}`), Email: "real@example.com"}
			err := result.recordClose(test.err, test.close)
			if test.err == nil {
				if err != nil || result.CloseError != errorText(test.close) || result.Email != "real@example.com" || len(result.StorageStateJSON) == 0 {
					t.Fatal("successful export was lost to cleanup failure")
				}
			} else if !errors.Is(err, loginErr) || test.close != nil && !errors.Is(err, closeErr) || result.CloseError != "" {
				t.Fatalf("login failure lost its primary or cleanup error: %v", err)
			}
		})
	}
}

func TestBrowserCloseAlwaysTerminatesTreeBeforeProfileRemoval(t *testing.T) {
	profile := t.TempDir()
	process := &browserProcess{profile: profile, done: make(chan struct{})}
	close(process.done)
	calls := 0
	terminate := func(ctx context.Context, got *browserProcess) error {
		calls++
		if got.terminated() {
			t.Fatal("parent exit alone reported the tree terminated")
		}
		deadline, ok := ctx.Deadline()
		if got != process || !ok || time.Until(deadline) > browserProcessCloseTimeout {
			t.Fatal("process tree cleanup lost its deadline or target")
		}
		if _, err := os.Stat(profile); err != nil {
			t.Fatal("profile was removed before process tree cleanup")
		}
		return nil
	}
	if err := process.close(browserProcessCloseTimeout, terminate); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !process.terminated() || !process.closed {
		t.Fatal("an exited parent skipped process tree cleanup")
	}
	if _, err := os.Stat(profile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("profile was not removed")
	}
	if err := process.close(browserProcessCloseTimeout, terminate); err != nil || calls != 1 {
		t.Fatal("successful Close was not idempotent")
	}
}

func TestBrowserCloseFailureRetainsProfileForRetry(t *testing.T) {
	profile := t.TempDir()
	lock := flock.New(filepath.Join(profile, profileLockName))
	if err := lock.Lock(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Unlock() })
	process := &browserProcess{profile: profile, lock: lock, done: make(chan struct{})}
	close(process.done)
	cleanupErr := errors.New("tree still active")
	if err := process.close(browserProcessCloseTimeout, func(context.Context, *browserProcess) error { return cleanupErr }); !errors.Is(err, cleanupErr) {
		t.Fatalf("failed tree cleanup = %v", err)
	}
	if process.terminated() || process.closed || !lock.Locked() {
		t.Fatal("failed tree cleanup reported the tree or profile released")
	}
	if _, err := os.Stat(profile); err != nil {
		t.Fatal("failed tree cleanup removed its profile")
	}
	if err := process.close(browserProcessCloseTimeout, func(context.Context, *browserProcess) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !process.closed || lock.Locked() {
		t.Fatal("successful retry did not finish process cleanup")
	}
	if _, err := os.Stat(profile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("successful retry retained the profile")
	}
}

func TestBrowserCloseRetainsProfileUntilOutputDrains(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		profile := t.TempDir()
		process := &browserProcess{profile: profile, done: make(chan struct{}), drained: make(chan struct{})}
		close(process.done)
		calls := 0
		terminate := func(context.Context, *browserProcess) error { calls++; return nil }
		if err := process.close(time.Second, terminate); !errors.Is(err, context.DeadlineExceeded) || !process.terminated() || process.closed {
			t.Fatalf("undrained output did not leave private cleanup pending: %v", err)
		}
		if _, err := os.Stat(profile); err != nil {
			t.Fatal(err)
		}
		close(process.drained)
		if err := process.close(time.Second, terminate); err != nil || calls != 1 || !process.closed {
			t.Fatalf("retry after drain: %v, tree stops: %d", err, calls)
		}
		if _, err := os.Stat(profile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retry did not remove the drained profile: %v", err)
		}
	})
}
