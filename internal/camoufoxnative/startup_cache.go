package camoufoxnative

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gofrs/flock"
)

// profileStartupDirectoryName 为非共享路径下回退保存启动缓存的目录名，启用共享目录后自动清理
const profileStartupDirectoryName = "profile-startup"

// sharedStartupCacheDirectoryName 为账户根目录下按浏览器版本与语言共享的启动缓存目录
const sharedStartupCacheDirectoryName = ".camoufox-startup-cache"

// startupCacheEntries 为 profile 中同一 Camoufox 安装的新 profile 可复用的启动缓存
var startupCacheEntries = []string{"compatibility.ini", "startupCache"}

// saveStartupCache 用浏览器退出后 profile 中的启动缓存替换账户缓存目录中保存的副本
func saveStartupCache(profile, cacheDirectory string) {
	// Keep writes relative to the existing account cache so cleanup cannot recreate it.
	cache, err := os.OpenRoot(cacheDirectory)
	if err != nil {
		return
	}
	defer cache.Close()
	staging := ".profile-startup-" + rand.Text()
	if err := cache.Mkdir(staging, 0o700); err != nil {
		return
	}
	defer cache.RemoveAll(staging)
	target, err := cache.OpenRoot(staging)
	if err != nil {
		return
	}
	if err := errors.Join(copyStartupCache(profile, target, false), target.Close()); err != nil {
		return
	}
	_ = cache.RemoveAll(profileStartupDirectoryName)
	_ = cache.Rename(staging, profileStartupDirectoryName)
}

// startupCacheFile 为启动缓存主文件在 profile 中的相对路径
var startupCacheFile = filepath.Join("startupCache", "startupCache.8.little")

// startupCachePlaceholder 为启动缓存主文件缺失时放入的无效内容
const startupCachePlaceholder = "placeholder"

// deferStartupCacheWrite 在 profile 缺少启动缓存主文件时放入占位文件，返回启动浏览器需要追加的环境变量
// 缺少该文件时 Firefox 在启动途中持锁写出它，主线程等到写完为止；有占位文件时改在退出时写
// 没有 compatibility.ini 的 profile 启动时会清空 startupCache 目录，占位文件放在目录外并由环境变量指定，这次运行不写缓存
func deferStartupCacheWrite(profile string) []string {
	target := filepath.Join(profile, startupCacheFile)
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	var environment []string
	if _, err := os.Stat(filepath.Join(profile, "compatibility.ini")); err != nil {
		target = filepath.Join(profile, "startup-cache")
		environment = []string{"MOZ_STARTUP_CACHE=" + target}
	}
	if os.MkdirAll(filepath.Dir(target), 0o700) != nil || os.WriteFile(target, []byte(startupCachePlaceholder), 0o600) != nil {
		return nil
	}
	return environment
}

// sanitizeCacheToken 把版本或语言标识中的非目录安全字符替换为下划线
func sanitizeCacheToken(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "default"
	}
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	return b.String()
}

// camoufoxVersionKey 从 application.ini [App] 读取 Version 与 BuildID 作为共享启动缓存版本前缀，缺失时回退 camoufoxRelease
func camoufoxVersionKey(executablePath string) string {
	candidates := []string{}
	if executablePath != "" {
		dir := filepath.Dir(executablePath)
		candidates = append(candidates, filepath.Join(dir, "application.ini"))
		if runtime.GOOS == "darwin" {
			candidates = append(candidates, filepath.Join(filepath.Dir(dir), "Resources", "application.ini"))
		}
	}
	for _, iniPath := range candidates {
		file, err := os.Open(iniPath)
		if err != nil {
			continue
		}
		var section, version, buildID string
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				section = line
				continue
			}
			if section != "[App]" {
				continue
			}
			if k, v, ok := strings.Cut(line, "="); ok {
				switch strings.TrimSpace(k) {
				case "Version":
					version = strings.TrimSpace(v)
				case "BuildID":
					buildID = strings.TrimSpace(v)
				}
			}
		}
		_ = file.Close()
		if version != "" {
			if buildID != "" {
				return sanitizeCacheToken(version + "-" + buildID)
			}
			return sanitizeCacheToken(version)
		}
	}
	return sanitizeCacheToken(camoufoxRelease)
}

func startupCacheLocale(locale string) string {
	locale = strings.TrimSpace(locale)
	if locale == "" {
		locale = "en-US"
	}
	return sanitizeCacheToken(locale)
}

// sharedStartupCacheRoot resolves the same versioned buckets for classic and shared hosts.
func sharedStartupCacheRoot(cacheDirectory string) string {
	switch filepath.Base(cacheDirectory) {
	case accountCacheDirectoryName:
		return filepath.Join(filepath.Dir(filepath.Dir(cacheDirectory)), sharedStartupCacheDirectoryName)
	case sharedCacheDirName:
		return filepath.Join(filepath.Dir(cacheDirectory), sharedStartupCacheDirectoryName)
	default:
		return ""
	}
}

// restoreStartupCacheFor 按版本与语言将共享启动缓存恢复到新建 profile（startupCache 优先硬链接，compatibility.ini 始终复制）
// 命中共享桶时清理同级每账户副本；未命中时回退从每账户副本复制
func restoreStartupCacheFor(cacheDirectory, profile, versionKey, locale string) {
	if cacheDirectory == "" {
		return
	}
	target, err := os.OpenRoot(profile)
	if err != nil {
		return
	}
	defer target.Close()
	legacy := filepath.Join(cacheDirectory, profileStartupDirectoryName)
	if root := sharedStartupCacheRoot(cacheDirectory); root != "" {
		bucket := filepath.Join(root, sanitizeCacheToken(versionKey)+"-"+startupCacheLocale(locale))
		if _, err := os.Stat(filepath.Join(bucket, "startupCache")); err == nil {
			if copyErr := copyStartupCache(bucket, target, true); copyErr == nil {
				_ = os.RemoveAll(legacy)
				return
			}
			// Unlink partial shared files before copying legacy bytes over them.
			for _, name := range startupCacheEntries {
				if err := target.RemoveAll(name); err != nil {
					return
				}
			}
		}
	}
	_ = copyStartupCache(legacy, target, false)
}

// saveStartupCacheFor 在浏览器退出后将 profile 启动缓存按版本与语言写入共享目录
// 写入时清理不匹配当前 versionKey 的旧桶及每账户副本；共享桶完整且出自同一安装目录，或锁争用时跳过
func saveStartupCacheFor(profile, cacheDirectory, versionKey, locale string) {
	if _, err := os.Stat(cacheDirectory); err != nil {
		return
	}
	if _, err := os.Stat(filepath.Join(profile, "startupCache")); err != nil {
		return
	}
	if data, err := os.ReadFile(filepath.Join(profile, startupCacheFile)); err == nil && string(data) == startupCachePlaceholder {
		_ = os.Remove(filepath.Join(profile, startupCacheFile))
	}
	legacy := filepath.Join(cacheDirectory, profileStartupDirectoryName)
	if root := sharedStartupCacheRoot(cacheDirectory); root != "" {
		parent, err := os.OpenRoot(filepath.Dir(root))
		if err != nil {
			return
		}
		defer parent.Close()
		if err := parent.Mkdir(sharedStartupCacheDirectoryName, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return
		}
		shared, err := parent.OpenRoot(sharedStartupCacheDirectoryName)
		if err != nil {
			return
		}
		defer shared.Close()
		lock := flock.New(filepath.Join(root, ".lock"))
		locked, err := lock.TryLock()
		if err != nil || !locked {
			return
		}
		defer func() { _ = lock.Unlock() }()
		prefix := sanitizeCacheToken(versionKey) + "-"
		bucketName := prefix + startupCacheLocale(locale)
		if entries, readErr := os.ReadDir(root); readErr == nil {
			for _, entry := range entries {
				name := entry.Name()
				if name == ".lock" || strings.HasPrefix(name, prefix) {
					continue
				}
				_ = shared.RemoveAll(name)
			}
		}
		target := filepath.Join(root, bucketName)
		if _, err := shared.Stat(filepath.Join(bucketName, startupCacheFile)); err == nil && sameStartupInstallation(target, profile) {
			_ = os.RemoveAll(legacy)
			return
		}
		staging := bucketName + ".new." + filepath.Base(profile)
		_ = shared.RemoveAll(staging)
		if err := shared.Mkdir(staging, 0o700); err != nil {
			return
		}
		stagingRoot, err := shared.OpenRoot(staging)
		if err != nil {
			_ = shared.RemoveAll(staging)
			return
		}
		if err := errors.Join(copyStartupCache(profile, stagingRoot, false), stagingRoot.Close()); err != nil {
			_ = shared.RemoveAll(staging)
			return
		}
		_ = shared.RemoveAll(bucketName)
		if err := shared.Rename(staging, bucketName); err != nil {
			_ = shared.RemoveAll(staging)
			return
		}
		_ = os.RemoveAll(legacy)
		return
	}
	saveStartupCache(profile, cacheDirectory)
}

// sameStartupInstallation 判断两份启动缓存是否出自同一安装目录的同一版本，Firefox 丢弃出自其他安装目录的启动缓存
func sameStartupInstallation(bucket, profile string) bool {
	saved, savedErr := os.ReadFile(filepath.Join(bucket, "compatibility.ini"))
	current, currentErr := os.ReadFile(filepath.Join(profile, "compatibility.ini"))
	return savedErr == nil && currentErr == nil && bytes.Equal(saved, current)
}

// copyStartupCache 复制启动缓存条目；allowLink 为真时 startupCache 优先硬链接，compatibility.ini 始终复制
func copyStartupCache(source string, target *os.Root, allowLink bool) error {
	for _, name := range startupCacheEntries {
		if _, err := os.Stat(filepath.Join(source, name)); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		useLink := allowLink && name == "startupCache"
		err := fs.WalkDir(os.DirFS(source), name, func(rel string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			from := filepath.Join(source, filepath.FromSlash(rel))
			to := filepath.FromSlash(rel)
			if useLink {
				if err := target.MkdirAll(filepath.Dir(to), 0o700); err != nil {
					return err
				}
				if err := os.Link(from, filepath.Join(target.Name(), to)); err == nil {
					return nil
				}
			}
			return copyStartupFile(from, target, to)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// copyStartupFile 以流式读写复制单个启动缓存文件并创建目标目录
func copyStartupFile(from string, directory *os.Root, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	if err := directory.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	target, err := directory.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(target, source); err != nil {
		_ = target.Close()
		return err
	}
	return target.Close()
}
