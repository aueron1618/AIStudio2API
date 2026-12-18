package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Mag1cFall/AIStudio2API/internal/aistudio"
	"github.com/Mag1cFall/AIStudio2API/internal/api"
)

// pairingRenewalName 是账户目录中保存配对续签凭据摘要与最近续签时间的文件
const pairingRenewalName = "pairing-renewal.json"

// pairingRenewal 是远程配对账户的续签凭据摘要与最近一次续签时间
type pairingRenewal struct {
	TokenSHA256 string    `json:"token_sha256"`
	RenewedAt   time.Time `json:"renewed_at,omitzero"`
}

func pairingTokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

// pairingRenewalCacheEntry 缓存账户目录中配对续签文件的解析结果
type pairingRenewalCacheEntry struct {
	hasToken  bool
	renewedAt time.Time
}

// pairingRenewalCache 按规范化账户目录路径缓存配对续签摘要，由 write/remove/clear 同步维护
var pairingRenewalCache = struct {
	sync.RWMutex
	entries map[string]pairingRenewalCacheEntry
}{entries: map[string]pairingRenewalCacheEntry{}}

func pairingRenewalCacheKey(directory string) string {
	if directory == "" {
		return ""
	}
	return filepath.Clean(directory)
}

func updatePairingRenewalCache(directory string, entry pairingRenewalCacheEntry) {
	key := pairingRenewalCacheKey(directory)
	if key == "" {
		return
	}
	pairingRenewalCache.Lock()
	pairingRenewalCache.entries[key] = entry
	pairingRenewalCache.Unlock()
}

func clearPairingRenewalCache(directory string) {
	key := pairingRenewalCacheKey(directory)
	if key == "" {
		return
	}
	pairingRenewalCache.Lock()
	delete(pairingRenewalCache.entries, key)
	pairingRenewalCache.Unlock()
}

func readPairingRenewal(directory string) (pairingRenewal, error) {
	var renewal pairingRenewal
	data, err := os.ReadFile(filepath.Join(directory, pairingRenewalName))
	if err != nil {
		return renewal, err
	}
	return renewal, json.Unmarshal(data, &renewal)
}

// pairingRenewalState 返回账户最近一次配对续签时间与是否存在续签凭据，优先命中进程内缓存
// 缓存未命中时持缓存写锁读盘回填，读出记录或文件不存在时回填，其他读取错误不回填
func pairingRenewalState(directory string) (*time.Time, bool) {
	key := pairingRenewalCacheKey(directory)
	if key == "" {
		return nil, false
	}
	pairingRenewalCache.RLock()
	entry, ok := pairingRenewalCache.entries[key]
	pairingRenewalCache.RUnlock()
	if !ok {
		pairingRenewalCache.Lock()
		if entry, ok = pairingRenewalCache.entries[key]; !ok {
			renewal, err := readPairingRenewal(directory)
			if err == nil {
				entry = pairingRenewalCacheEntry{
					hasToken:  renewal.TokenSHA256 != "",
					renewedAt: renewal.RenewedAt,
				}
			}
			if err == nil || errors.Is(err, os.ErrNotExist) {
				pairingRenewalCache.entries[key] = entry
			}
		}
		pairingRenewalCache.Unlock()
	}
	if entry.renewedAt.IsZero() {
		return nil, entry.hasToken
	}
	renewed := entry.renewedAt
	return &renewed, entry.hasToken
}

// writePairingRenewal 以 0o600 权限写入账户目录中的配对续签记录
func writePairingRenewal(directory string, renewal pairingRenewal) error {
	data, err := json.Marshal(renewal)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, ".pairing-renewal-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(directory, pairingRenewalName)); err != nil {
		return err
	}
	updatePairingRenewalCache(directory, pairingRenewalCacheEntry{
		hasToken:  renewal.TokenSHA256 != "",
		renewedAt: renewal.RenewedAt,
	})
	return nil
}

// removePairingRenewal 删除账户目录中的配对续签记录，非配对重新导入或浏览器登录后不再保留旧配对标记
func removePairingRenewal(directory string) error {
	if err := os.Remove(filepath.Join(directory, pairingRenewalName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	updatePairingRenewalCache(directory, pairingRenewalCacheEntry{})
	return nil
}

func hasPairingRenewal(directory string) bool {
	_, hasToken := pairingRenewalState(directory)
	return hasToken
}

// pairingRenewedAt 返回账户最近一次配对续签时间，未续签或无记录时返回 nil
func pairingRenewedAt(directory string) *time.Time {
	renewedAt, _ := pairingRenewalState(directory)
	return renewedAt
}

func (admin *runtimeAdmin) savePairingRenewal(accountID string, token string) error {
	account, err := admin.pool.Account(accountID)
	if err != nil {
		return err
	}
	return writePairingRenewal(account.Directory, pairingRenewal{TokenSHA256: pairingTokenDigest(token)})
}

// RenewAccountCookies 在取得账户独占租约前后均以常量时间校验配对续签摘要。
// 验证登录邮箱和 AI Studio 访问后重置 Worker、保存 Cookie 并记录续签时间。
// 调用方（runtimeManager）须持 accountsMu 读锁以阻止期间生成服务换代
func (admin *runtimeAdmin) RenewAccountCookies(ctx context.Context, accountID string, token string, cookies []aistudio.StateCookie) (api.AdminAccount, error) {
	account, err := admin.pool.Account(accountID)
	invalidToken := &adminOperationError{
		status: http.StatusUnauthorized, code: "pairing_renewal_invalid", message: "Pairing renewal token is invalid",
	}
	if err != nil || token == "" {
		return api.AdminAccount{}, invalidToken
	}
	renewal, err := readPairingRenewal(account.Directory)
	if err != nil || subtle.ConstantTimeCompare([]byte(pairingTokenDigest(token)), []byte(renewal.TokenSHA256)) != 1 {
		return api.AdminAccount{}, invalidToken
	}
	verified, err := importCookieState(cookies)
	if err != nil {
		return api.AdminAccount{}, invalidAccount(err)
	}
	lease, err := admin.pool.AcquireAccount(ctx, account.ID)
	if err != nil {
		return api.AdminAccount{}, accountOperationError(err)
	}
	account = lease.Account()
	renewal, err = readPairingRenewal(account.Directory)
	if err != nil || subtle.ConstantTimeCompare([]byte(pairingTokenDigest(token)), []byte(renewal.TokenSHA256)) != 1 {
		return api.AdminAccount{}, errors.Join(invalidToken, lease.Release())
	}
	if err := admin.rejectRestrictedAccount(account.ID); err != nil {
		return api.AdminAccount{}, errors.Join(err, lease.Release())
	}
	proxy := account.EffectiveProxy(admin.currentGlobalProxy())
	identity, err := admin.verifyCookieState(ctx, &verified, proxy, account.Config.AuthUser)
	if err != nil {
		return api.AdminAccount{}, errors.Join(cookieVerificationError(err, "http"), lease.Release())
	}
	if !strings.EqualFold(strings.TrimSpace(identity.Email), account.ID) {
		return api.AdminAccount{}, errors.Join(invalidAccount(fmt.Errorf("续签 Cookie 登录邮箱与账户不一致")), lease.Release())
	}
	if _, err := aistudio.NewSigner().Authorization(verified); err != nil {
		return api.AdminAccount{}, errors.Join(invalidAccount(fmt.Errorf("验证后的 Cookie 不完整或已过期")), lease.Release())
	}
	if err := admin.checkAccountAccess(ctx, account.ID, &verified, proxy, account.Config.AuthUser); err != nil {
		return api.AdminAccount{}, errors.Join(err, lease.Release())
	}
	if err := ctx.Err(); err != nil {
		return api.AdminAccount{}, errors.Join(err, lease.Release())
	}
	previous := account.StorageState
	state := previous
	state.Cookies = verified.Cookies
	if previous.DeviceBoundSession() || verified.DeviceBoundSession() {
		state.MarkDeviceBound()
	}
	if err := admin.workers.Reset(account.ID); err != nil {
		return api.AdminAccount{}, errors.Join(err, lease.Release())
	}
	if err := ctx.Err(); err != nil {
		return api.AdminAccount{}, errors.Join(err, lease.Release())
	}
	if err := lease.SaveStorageState(state); err != nil {
		return api.AdminAccount{}, errors.Join(err, lease.Release())
	}
	renewal.RenewedAt = time.Now().UTC()
	if err := writePairingRenewal(account.Directory, renewal); err != nil {
		return api.AdminAccount{}, errors.Join(err, lease.SaveStorageState(previous), lease.Release())
	}
	if err := admin.service.changeModels(func() error { return admin.pool.MarkReady(account.ID) }); err != nil {
		return api.AdminAccount{}, errors.Join(err, lease.Release())
	}
	if err := lease.Release(); err != nil {
		return api.AdminAccount{}, err
	}
	admin.requests.log(account.Config.Label, "INFO", "账户由配对电脑续签")
	return admin.account(account.ID)
}
