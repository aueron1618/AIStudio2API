package camoufoxnative

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gofrs/flock"
)

const accountCacheDirectoryName = "camoufox-cache"

const legacyCloakProfileDirectoryName = "cloak-profile"

const accountCacheCapacityKB = 32768

// retiringCaches 记录正在后台关闭中的 Worker 仍占用的账户缓存目录
var retiringCaches sync.Map

// cacheLockPoll 为等待后台关闭中的 Worker 释放缓存锁的轮询间隔
const cacheLockPoll = 50 * time.Millisecond

// lockAccountCache 尝试独占账户浏览器缓存目录
//   - 获取成功：返回目录、已加锁的 flock 与 pending=false
//   - 目录正由后台关闭中的 Worker 占用：返回目录、未加锁的 flock 与 pending=true，调用方须在载入页面前等锁
//   - 被同账户其他实例占用：返回空目录与 nil
func lockAccountCache(storageStatePath string) (string, *flock.Flock, bool, error) {
	directory := filepath.Join(filepath.Dir(storageStatePath), accountCacheDirectoryName)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", nil, false, fmt.Errorf("创建账户浏览器缓存目录: %w", err)
	}
	lock := flock.New(filepath.Join(directory, ".lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return "", nil, false, fmt.Errorf("锁定账户浏览器缓存: %w", err)
	}
	if locked {
		cleanStaleProfileStaging(directory)
		removeLegacyCloakProfile(storageStatePath)
		return directory, lock, false, nil
	}
	if _, retiring := retiringCaches.Load(directory); retiring {
		return directory, lock, true, nil
	}
	return "", nil, false, nil
}

func removeLegacyCloakProfile(storageStatePath string) {
	if storageStatePath == "" {
		return
	}
	_ = os.RemoveAll(filepath.Join(filepath.Dir(storageStatePath), legacyCloakProfileDirectoryName))
}

// RemoveAccountCache clears the account cache while preserving its lock file and any shared cache.
func RemoveAccountCache(storageStatePath string) (err error) {
	if storageStatePath == "" {
		return nil
	}
	removeLegacyCloakProfile(storageStatePath)
	directory := filepath.Join(filepath.Dir(storageStatePath), accountCacheDirectoryName)
	_, err = os.Stat(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取账户浏览器缓存: %w", err)
	}
	lock := flock.New(filepath.Join(directory, ".lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return fmt.Errorf("锁定账户浏览器缓存: %w", err)
	}
	if !locked {
		return nil
	}
	defer func() { err = errors.Join(err, releaseAccountCache(lock)) }()
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("读取账户浏览器缓存: %w", err)
	}
	for _, entry := range entries {
		if entry.Name() == ".lock" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(directory, entry.Name())); err != nil {
			return fmt.Errorf("删除账户浏览器缓存: %w", err)
		}
	}
	// Keep the lock inode and directory so a new browser cannot lock an unlinked file.
	return nil
}

func releaseAccountCache(lock *flock.Flock) error {
	if lock == nil {
		return nil
	}
	if err := lock.Unlock(); err != nil {
		return fmt.Errorf("释放账户浏览器缓存: %w", err)
	}
	return nil
}

func cachePreferences(directory string) map[string]any {
	return map[string]any{
		"browser.cache.disk.parent_directory":   directory,
		"browser.cache.disk.smart_size.enabled": false,
		"browser.cache.disk.capacity":           accountCacheCapacityKB,
		// JS 字节码缓存的 zlib 压缩级别，1 表示最快压缩
		"browser.cache.jsbc_compression_level": 1,
	}
}
