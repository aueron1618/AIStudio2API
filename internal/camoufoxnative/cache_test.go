package camoufoxnative

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveAccountCacheRetainsLockAndActiveContents(t *testing.T) {
	storage := filepath.Join(t.TempDir(), "storage-state.json")
	if err := RemoveAccountCache(storage); err != nil {
		t.Fatal(err)
	}
	directory, lock, pending, err := lockAccountCache(storage)
	if err != nil {
		t.Fatal(err)
	}
	if pending {
		t.Fatal("fresh cache unexpectedly waited for retirement")
	}
	t.Cleanup(func() { _ = releaseAccountCache(lock) })
	path := filepath.Join(directory, "entry")
	if err := os.WriteFile(path, []byte("active-cache"), 0o600); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(directory, ".lock")
	before, err := os.Stat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := RemoveAccountCache(storage); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "active-cache" {
		t.Fatal("cleanup changed a live browser's cache")
	}
	if err := releaseAccountCache(lock); err != nil {
		t.Fatal(err)
	}
	if err := RemoveAccountCache(storage); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("inactive cache was not removed: %v", err)
	}
	after, err := os.Stat(lockPath)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("cleanup removed the shared cache lock inode")
	}
	_, next, pending, err := lockAccountCache(storage)
	if err != nil || next == nil {
		t.Fatalf("cleanup did not release its cache lock: %v", err)
	}
	if pending {
		t.Fatal("released cache unexpectedly waited for retirement")
	}
	if err := releaseAccountCache(next); err != nil {
		t.Fatal(err)
	}
}

func TestCopyStartupFileStreamsAndTruncates(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "source"), filepath.Join("nested", "target")
	directory, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer directory.Close()
	data := bytes.Repeat([]byte("startup-cache\x00"), 100000)
	if err := os.WriteFile(from, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]byte{data, []byte("shorter")} {
		if err := os.WriteFile(from, want, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := copyStartupFile(from, directory, to); err != nil {
			t.Fatal(err)
		}
		if got, err := directory.ReadFile(to); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("copied cache differs: %v", err)
		}
	}
}

func TestStartupCacheDoesNotRecreateRemovedAccountCache(t *testing.T) {
	profile := t.TempDir()
	entry := filepath.Join("startupCache", "fixture.bin")
	if err := os.Mkdir(filepath.Join(profile, filepath.Dir(entry)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, entry), []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "account")
	if err := os.Mkdir(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	saveStartupCacheFor(profile, cache, "fixture", "en-US")
	next := t.TempDir()
	restoreStartupCacheFor(cache, next, "fixture", "en-US")
	if data, err := os.ReadFile(filepath.Join(next, entry)); err != nil || string(data) != "fixture" {
		t.Fatalf("restored startup cache = %q, %v", data, err)
	}
	if err := os.RemoveAll(cache); err != nil {
		t.Fatal(err)
	}
	saveStartupCacheFor(profile, cache, "fixture", "en-US")
	if _, err := os.Stat(cache); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("removed account cache was recreated: %v", err)
	}
}

func TestClassicAndSharedHostUseSameVersionedStartupCache(t *testing.T) {
	root, profile := t.TempDir(), t.TempDir()
	shared := filepath.Join(root, sharedCacheDirName)
	classic := filepath.Join(root, "account", accountCacheDirectoryName)
	for _, dir := range []string{shared, classic, filepath.Join(profile, "startupCache")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	entry := filepath.Join("startupCache", "fixture.bin")
	if err := os.WriteFile(filepath.Join(profile, entry), []byte("shared start"), 0o600); err != nil {
		t.Fatal(err)
	}
	saveStartupCacheFor(profile, shared, "fixture", "en-US")
	next := t.TempDir()
	restoreStartupCacheFor(classic, next, "fixture", "fr-FR")
	if _, err := os.Stat(filepath.Join(next, entry)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("restored a different language's cache: %v", err)
	}
	restoreStartupCacheFor(classic, next, "fixture", "en-US")
	if data, err := os.ReadFile(filepath.Join(next, entry)); err != nil || string(data) != "shared start" {
		t.Fatalf("classic browser did not restore the shared host startup cache: %q, %v", data, err)
	}
}
