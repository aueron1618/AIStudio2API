package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Mag1cFall/AIStudio2API/internal/bindelta"
	"github.com/klauspost/compress/zstd"
)

// makeTestDeltaPatch 构造测试用最小 AISBSD01 补丁（整段差值叠加+末尾增量）
func makeTestDeltaPatch(t *testing.T, oldData, newData []byte) []byte {
	t.Helper()
	common := min(len(oldData), len(newData))
	diff := make([]byte, common)
	for i := range common {
		diff[i] = newData[i] - oldData[i]
	}
	extra := newData[common:]
	var ctrl [24]byte
	binary.LittleEndian.PutUint64(ctrl[0:8], uint64(common))
	binary.LittleEndian.PutUint64(ctrl[8:16], uint64(len(extra)))
	binary.LittleEndian.PutUint64(ctrl[16:24], 0)

	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	ctrlZ := enc.EncodeAll(ctrl[:], nil)
	diffZ := enc.EncodeAll(diff, nil)
	extraZ := enc.EncodeAll(extra, nil)

	var out bytes.Buffer
	out.WriteString(bindelta.Magic)
	var hdr [32]byte
	binary.LittleEndian.PutUint64(hdr[0:8], uint64(len(newData)))
	binary.LittleEndian.PutUint64(hdr[8:16], uint64(len(ctrlZ)))
	binary.LittleEndian.PutUint64(hdr[16:24], uint64(len(diffZ)))
	binary.LittleEndian.PutUint64(hdr[24:32], uint64(len(extraZ)))
	out.Write(hdr[:])
	out.Write(ctrlZ)
	out.Write(diffZ)
	out.Write(extraZ)
	return out.Bytes()
}

func makeTestZipArchive(t *testing.T, entryName string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(entryName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (u *selfUpdater) resolveUpdatePayload(
	ctx context.Context,
	release *githubRelease,
	targetKey string,
	basePath string,
	fallbackAsset string,
	archiveBinary string,
) ([]byte, error) {
	stream, size, err := u.resolveUpdateStream(ctx, release, targetKey, basePath, fallbackAsset, archiveBinary)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	var buf bytes.Buffer
	if size > 0 {
		buf.Grow(int(size))
	}
	if _, err := io.Copy(&buf, stream); err != nil {
		return nil, fmt.Errorf("读取发行包: %w", err)
	}
	return buf.Bytes(), nil
}

func TestResolveUpdatePayloadDeltaFullAndFallback(t *testing.T) {
	const tag = "v1.2.3"
	const deltaName, fullName, fallbackName = "delta.bsz", "full.exe.zst", "fallback.zip"
	oldBin := bytes.Repeat([]byte("OLD-BINARY-DATA-0123456789abcdef"), 128)
	newBin := append(bytes.Repeat([]byte("NEW-BINARY-DATA-0123456789abcdef"), 128), []byte("EXTRA-TAIL")...)
	patch := makeTestDeltaPatch(t, oldBin, newBin)

	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	fullZst := enc.EncodeAll(newBin, nil)
	enc.Close()
	fallbackZip := makeTestZipArchive(t, "aistudio2api-"+tag+"-windows-amd64/aistudio2api.exe", newBin)

	// 验证 bindelta.Apply 逐字节精确重建
	rebuilt, err := bindelta.Apply(oldBin, patch)
	if err != nil || !bytes.Equal(rebuilt, newBin) {
		t.Fatalf("bindelta.Apply failed: err=%v equal=%v", err, bytes.Equal(rebuilt, newBin))
	}

	for _, tc := range []struct {
		name        string
		want        []string
		corrupt     string
		wrongTag    bool
		noManifest  bool
		wrongBase   bool
		badPatch    bool
		badChecksum bool
		digestOnly  bool
		noFull      bool
		wantErr     bool
	}{
		{name: "delta_hit", want: []string{updateManifestAsset, deltaName}},
		{name: "digest_only_manifest_delta_hit", digestOnly: true, want: []string{updateManifestAsset, deltaName}},
		{name: "digest_only_manifest_falls_back_to_zip", digestOnly: true, wrongBase: true, want: []string{updateManifestAsset, fallbackName}},
		{name: "missing_full_falls_back_to_zip", noFull: true, want: []string{updateManifestAsset, fallbackName}},
		{name: "corrupt_delta_falls_back_to_zst", corrupt: deltaName, want: []string{updateManifestAsset, deltaName, fullName}},
		{name: "invalid_delta_falls_back_to_zst", badPatch: true, want: []string{updateManifestAsset, deltaName, fullName}},
		{name: "unmatched_baseline_uses_zst", wrongBase: true, want: []string{updateManifestAsset, fullName}},
		{name: "corrupt_zst_returns_error", wrongBase: true, corrupt: fullName, want: []string{updateManifestAsset, fullName}, wantErr: true},
		{name: "wrong_output_digest_returns_error", wrongBase: true, badChecksum: true, want: []string{updateManifestAsset, fullName}, wantErr: true},
		{name: "unverified_manifest_falls_back_to_zip", corrupt: updateManifestAsset, want: []string{updateManifestAsset, fallbackName}},
		{name: "wrong_manifest_tag_falls_back_to_zip", wrongTag: true, want: []string{updateManifestAsset, fallbackName}},
		{name: "missing_manifest_falls_back_to_zip", noManifest: true, want: []string{fallbackName}},
		{name: "unverified_zip_fallback_is_rejected", noManifest: true, corrupt: fallbackName, want: []string{fallbackName}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseExe := filepath.Join(t.TempDir(), "aistudio2api.exe")
			base := oldBin
			if tc.wrongBase {
				base = []byte("different local build")
			}
			if err := os.WriteFile(baseExe, base, 0o755); err != nil {
				t.Fatal(err)
			}
			candidate := patch
			if tc.badPatch {
				candidate = patch[:40]
			}
			full := &updateFullAsset{Asset: fullName, SHA256: sha256Hex(newBin), Size: int64(len(fullZst))}
			if tc.digestOnly {
				full.Asset, full.Size = "", 0
			}
			if tc.badChecksum {
				full.SHA256 = sha256Hex(oldBin)
			}
			if tc.noFull {
				full = nil
			}
			manifest := updateManifest{Tag: tag, Targets: map[string]updateTargetAssets{
				"windows-amd64": {Full: full, Deltas: []updateDeltaAsset{{
					From: "v1.2.2", FromSHA256: sha256Hex(oldBin), Asset: deltaName,
					SHA256: sha256Hex(candidate), Size: int64(len(candidate)),
				}}},
			}}
			if tc.wrongTag {
				manifest.Tag = "v1.2.4"
			}
			manifestJSON, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			signed := map[string][]byte{fallbackName: fallbackZip, deltaName: candidate, fullName: fullZst}
			if !tc.noManifest {
				signed[updateManifestAsset] = manifestJSON
			}
			served := maps.Clone(signed)
			if tc.corrupt != "" {
				served[tc.corrupt] = bytes.Clone(served[tc.corrupt])
				served[tc.corrupt][0] ^= 1
			}
			var mu sync.Mutex
			var fetched []string
			metadataRequests := 0
			const assetsPath = testReleasePath + "/releases/download/" + tag + "/"
			u := newTestUpdater(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.URL.Path == testReleaseAPI+tag {
					metadataRequests++
					origin := "http://" + r.Host
					metadata := githubRelease{TagName: tag, HTMLURL: origin + testTagPath}
					for name, data := range signed {
						metadata.Assets = append(metadata.Assets, githubAsset{
							Name: name, URL: origin + assetsPath + name, Digest: "sha256:" + sha256Hex(data), Size: int64(len(data)),
						})
					}
					if err := json.NewEncoder(w).Encode(metadata); err != nil {
						t.Error(err)
					}
					return
				}
				name := path.Base(r.URL.Path)
				if !strings.HasPrefix(r.URL.Path, assetsPath) || served[name] == nil {
					t.Errorf("unexpected download path: %s", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				fetched = append(fetched, name)
				_, _ = w.Write(served[name])
			})
			release := &githubRelease{TagName: tag, HTMLURL: u.repoURL() + "/releases/tag/" + tag}
			got, err := u.resolveUpdatePayload(t.Context(), release, "windows-amd64", baseExe, fallbackName, "aistudio2api.exe")
			if tc.wantErr {
				if err == nil || got != nil {
					t.Fatal("unverified update reached the installer")
				}
			} else if err != nil || !bytes.Equal(got, newBin) || u.progress.Stage != "verify" {
				t.Fatalf("resolve update: error=%v verified=%t stage=%s", err, bytes.Equal(got, newBin), u.progress.Stage)
			}
			unchanged, err := os.ReadFile(baseExe)
			if err != nil || !bytes.Equal(unchanged, base) {
				t.Fatal("verification changed the installed executable")
			}
			mu.Lock()
			defer mu.Unlock()
			if metadataRequests != 1 || !slices.Equal(fetched, tc.want) {
				t.Fatalf("metadata requests=%d downloads=%v, want metadata once and downloads=%v", metadataRequests, fetched, tc.want)
			}
		})
	}
}

func TestApplyBinaryDeltaRejectsInvalidLengths(t *testing.T) {
	oldBin, newBin := []byte("old"), []byte("new-data")
	patch := makeTestDeltaPatch(t, oldBin, newBin)
	for _, tc := range []struct {
		name  string
		field int
		value uint64
	}{
		{"empty output", 8, 0},
		{"oversized output", 8, maxUpdatePayloadBytes + 1},
		{"incomplete output", 8, uint64(len(newBin) + 1)},
		{"expanded beyond output", 8, 1},
		{"control length overflow", 16, ^uint64(0)},
		{"diff length overflow", 24, ^uint64(0)},
		{"extra length mismatch", 32, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := bytes.Clone(patch)
			binary.LittleEndian.PutUint64(bad[tc.field:], tc.value)
			if out, err := applyBinaryDelta(oldBin, bad); err == nil || out != nil {
				t.Fatal("invalid delta produced installer bytes")
			}
		})
	}
}
