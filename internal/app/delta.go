package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
)

const (
	// updateManifestAsset 是随发行版本上传的更新清单文件名，列出各目标的高压缩整包与跨版本差分补丁
	updateManifestAsset = "update-manifest.json"
	// binaryDeltaMagic 标识采用 zstd 压缩三流（ctrl/diff/extra）的二进制差分补丁格式
	binaryDeltaMagic = "AISBSD01"
	maxDeltaControls = 32 << 20
)

// updateManifest 描述单个发行版本可下载的高压缩整包与跨版本差分补丁
type updateManifest struct {
	Tag     string                        `json:"tag"`
	Targets map[string]updateTargetAssets `json:"targets"`
}

// updateTargetAssets 列出同一平台架构目标的高压缩整包与来自历史版本的差分补丁
type updateTargetAssets struct {
	Full   *updateFullAsset   `json:"full,omitempty"`
	Deltas []updateDeltaAsset `json:"deltas,omitempty"`
}

// updateFullAsset records the compressed asset size and the uncompressed binary's SHA-256.
type updateFullAsset struct {
	Asset  string `json:"asset"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// updateDeltaAsset 描述从历史版本 From 重建目标文件的差分补丁
// FromSHA256 为本地基线文件摘要，SHA256 与 Size 为补丁文件本身的摘要与字节数
type updateDeltaAsset struct {
	From       string `json:"from"`
	FromSHA256 string `json:"from_sha256"`
	Asset      string `json:"asset"`
	SHA256     string `json:"sha256"`
	Size       int64  `json:"size"`
}

// applyBinaryDelta 将 AISBSD01 差分补丁应用到 oldData，逐字节重建目标二进制
// 格式：40 字节头（"AISBSD01" + 小端 uint64 的 newSize/ctrlLen/diffLen/extraLen）后接三段 zstd 流
// ctrl 每条 24 字节（小端 int64：addLen/copyLen/seek）；add 阶段越界基准字节视为 0 且按字节模 256 累加
// 结束时要求 newPos、diffPos、extraPos 全部恰好耗尽
func applyBinaryDelta(oldData, patch []byte) ([]byte, error) {
	if len(patch) < 40 || string(patch[:8]) != binaryDeltaMagic {
		return nil, errors.New("差分补丁头部无效")
	}
	newSize := binary.LittleEndian.Uint64(patch[8:16])
	ctrlLen := binary.LittleEndian.Uint64(patch[16:24])
	diffLen := binary.LittleEndian.Uint64(patch[24:32])
	extraLen := binary.LittleEndian.Uint64(patch[32:40])
	remaining := uint64(len(patch) - 40)
	if newSize == 0 || newSize > maxUpdatePayloadBytes || ctrlLen > remaining ||
		diffLen > remaining-ctrlLen || extraLen != remaining-ctrlLen-diffLen {
		return nil, errors.New("差分补丁流长度无效")
	}

	ctrlEnd := 40 + int(ctrlLen)
	diffEnd := ctrlEnd + int(diffLen)
	ctrl, err := decodeZstdBytes(patch[40:ctrlEnd], maxDeltaControls)
	if err != nil {
		return nil, fmt.Errorf("解压差分控制流: %w", err)
	}
	diff, err := decodeZstdBytes(patch[ctrlEnd:diffEnd], int64(newSize))
	if err != nil {
		return nil, fmt.Errorf("解压差分差值流: %w", err)
	}
	extra, err := decodeZstdBytes(patch[diffEnd:], int64(newSize)-int64(len(diff)))
	if err != nil {
		return nil, fmt.Errorf("解压差分增量流: %w", err)
	}
	if len(ctrl)%24 != 0 || len(diff)+len(extra) != int(newSize) {
		return nil, errors.New("差分解压流长度无效")
	}

	out := make([]byte, int(newSize))
	var oldPos int64
	newPos, diffPos, extraPos := 0, 0, 0
	for cursor := 0; cursor < len(ctrl); cursor += 24 {
		addLen := int64(binary.LittleEndian.Uint64(ctrl[cursor : cursor+8]))
		copyLen := int64(binary.LittleEndian.Uint64(ctrl[cursor+8 : cursor+16]))
		seek := int64(binary.LittleEndian.Uint64(ctrl[cursor+16 : cursor+24]))
		if addLen < 0 || copyLen < 0 || oldPos+addLen < oldPos ||
			addLen > int64(min(len(out)-newPos, len(diff)-diffPos)) {
			return nil, errors.New("差分补丁控制记录越界")
		}
		for i := range int(addLen) {
			var base byte
			if idx := oldPos + int64(i); idx >= 0 && idx < int64(len(oldData)) {
				base = oldData[idx]
			}
			out[newPos+i] = base + diff[diffPos+i]
		}
		oldPos += addLen
		newPos += int(addLen)
		diffPos += int(addLen)

		if copyLen > int64(min(len(out)-newPos, len(extra)-extraPos)) {
			return nil, errors.New("差分补丁增量记录越界")
		}
		copy(out[newPos:newPos+int(copyLen)], extra[extraPos:extraPos+int(copyLen)])
		newPos += int(copyLen)
		extraPos += int(copyLen)
		next := oldPos + seek
		if seek > 0 && next < oldPos || seek < 0 && next > oldPos {
			return nil, errors.New("差分补丁基准偏移越界")
		}
		oldPos = next
	}
	if newPos != len(out) || diffPos != len(diff) || extraPos != len(extra) {
		return nil, errors.New("差分补丁未完整覆盖目标文件")
	}
	return out, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func decodeZstdBytes(compressed []byte, limit int64) ([]byte, error) {
	decoder, err := zstd.NewReader(bytes.NewReader(compressed), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(max(uint64(limit), 32<<20)))
	if err != nil {
		return nil, err
	}
	defer decoder.Close()
	plain, err := io.ReadAll(io.LimitReader(decoder, limit+1))
	if int64(len(plain)) > limit {
		return nil, errors.New("解压后大小超出限制")
	}
	return plain, err
}

func (d *releaseDownload) fetchUpdateManifest(ctx context.Context) (*updateManifest, error) {
	ctx, cancel := context.WithTimeout(ctx, releaseCheckTimeout)
	defer cancel()
	body, err := d.asset(ctx, updateManifestAsset, maxReleaseMetadataBytes)
	if err != nil {
		return nil, err
	}
	var manifest updateManifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return nil, err
	}
	if manifest.Tag != d.metadata.TagName || len(manifest.Targets) == 0 {
		return nil, errors.New("更新清单版本不匹配或缺少目标条目")
	}
	return &manifest, nil
}

// resolveUpdateStream 按更新清单获取目标可执行文件流与未压缩字节数
// 命中 targetKey 时先试 .bsz 差分补丁，未命中或校验失败改用同目标 .zst 整包；.zst 失败或 ctx 取消直接报错
// 清单缺失、未含 targetKey 或缺少 .zst 条目时下载 fallbackAsset（archiveBinary 非空时解包）
func (u *selfUpdater) resolveUpdateStream(
	ctx context.Context,
	release *githubRelease,
	targetKey string,
	basePath string,
	fallbackAsset string,
	archiveBinary string,
) (io.ReadCloser, int64, error) {
	download, err := u.prepareReleaseDownload(ctx, release)
	if err != nil {
		return nil, 0, err
	}
	defer download.client.CloseIdleConnections()
	if manifest, err := download.fetchUpdateManifest(ctx); err == nil {
		if target, ok := manifest.Targets[targetKey]; ok {
			if rebuilt, ok := download.tryDeltaUpdate(ctx, basePath, target); ok {
				if err := ctx.Err(); err != nil {
					return nil, 0, err
				}
				return io.NopCloser(bytes.NewReader(rebuilt)), int64(len(rebuilt)), nil
			}
			if ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			if target.Full != nil && target.Full.Asset != "" && target.Full.SHA256 != "" && strings.HasSuffix(target.Full.Asset, ".zst") {
				full, err := download.downloadCompressedFullUpdate(ctx, target.Full)
				if err != nil {
					return nil, 0, err
				}
				return io.NopCloser(bytes.NewReader(full)), int64(len(full)), nil
			}
		}
	} else if ctx.Err() == nil && u.requests != nil {
		u.requests.log("service", "WARN", "读取更新清单失败，改用传统发行包", "error", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	archive, err := download.asset(ctx, fallbackAsset, maxUpdatePayloadBytes)
	if err != nil {
		return nil, 0, err
	}
	if archiveBinary == "" {
		return io.NopCloser(bytes.NewReader(archive)), int64(len(archive)), nil
	}
	return openArchiveExecutable(archive, fallbackAsset, archiveBinary)
}

// tryDeltaUpdate verifies the local baseline, the patch and the reconstructed binary before handing it to the installer.
func (d *releaseDownload) tryDeltaUpdate(ctx context.Context, basePath string, target updateTargetAssets) ([]byte, bool) {
	u := d.updater
	if basePath == "" || len(target.Deltas) == 0 || target.Full == nil || target.Full.SHA256 == "" {
		return nil, false
	}
	var candidate *updateDeltaAsset
	for i := range target.Deltas {
		if target.Deltas[i].From == u.version {
			candidate = &target.Deltas[i]
			break
		}
	}
	if candidate == nil || !strings.HasSuffix(candidate.Asset, ".bsz") || candidate.FromSHA256 == "" || candidate.SHA256 == "" ||
		candidate.Size <= 0 || candidate.Size > maxUpdatePayloadBytes {
		return nil, false
	}
	info, err := os.Stat(basePath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxUpdatePayloadBytes {
		return nil, false
	}
	file, err := os.Open(basePath)
	if err != nil {
		return nil, false
	}
	oldData, err := io.ReadAll(io.LimitReader(file, maxUpdatePayloadBytes+1))
	_ = file.Close()
	if err != nil || len(oldData) > maxUpdatePayloadBytes {
		return nil, false
	}
	if !strings.EqualFold(sha256Hex(oldData), candidate.FromSHA256) {
		return nil, false
	}
	patchBytes, err := d.asset(ctx, candidate.Asset, candidate.Size)
	if err != nil {
		if ctx.Err() == nil && u.requests != nil {
			u.requests.log("service", "WARN", "差分补丁不可用，改用完整发行包", "error", err)
		}
		return nil, false
	}
	if int64(len(patchBytes)) != candidate.Size || !strings.EqualFold(sha256Hex(patchBytes), candidate.SHA256) {
		if u.requests != nil {
			u.requests.log("service", "WARN", "差分补丁校验失败，改用完整发行包")
		}
		return nil, false
	}
	rebuilt, err := applyBinaryDelta(oldData, patchBytes)
	if err != nil {
		if u.requests != nil {
			u.requests.log("service", "WARN", "应用差分补丁失败，改用完整发行包", "error", err)
		}
		return nil, false
	}
	if !strings.EqualFold(sha256Hex(rebuilt), target.Full.SHA256) {
		if u.requests != nil {
			u.requests.log("service", "WARN", "差分重建结果校验失败，改用完整发行包")
		}
		return nil, false
	}
	return rebuilt, true
}

// downloadCompressedFullUpdate 下载并解压 .zst 整包，按 full.SHA256 校验解压后二进制完整性
func (d *releaseDownload) downloadCompressedFullUpdate(ctx context.Context, full *updateFullAsset) ([]byte, error) {
	if full.Size <= 0 || full.Size > maxUpdatePayloadBytes {
		return nil, errors.New("高压缩整包大小无效")
	}
	compressed, err := d.asset(ctx, full.Asset, full.Size)
	if err != nil {
		return nil, err
	}
	if int64(len(compressed)) != full.Size {
		return nil, errors.New("高压缩整包大小与清单不一致")
	}
	plain, err := decodeZstdBytes(compressed, maxUpdatePayloadBytes)
	if err != nil {
		return nil, fmt.Errorf("解压高压缩整包: %w", err)
	}
	if len(plain) == 0 || !strings.EqualFold(sha256Hex(plain), full.SHA256) {
		return nil, errors.New("校验高压缩整包失败: 摘要不匹配或内容为空")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return plain, nil
}
