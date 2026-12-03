package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// voiceStore 是自定义声音目录：每个声音为 <id>.json 与试听音频 <id>.wav
// 约束：mu 保护目录中文件的读取、写入与删除，避免并发删除时出现部分文件或 Windows 删除挂起错误
type voiceStore struct {
	dir string
	mu  sync.RWMutex
}

// list 返回全部自定义声音，最新的在前
func (store *voiceStore) list() ([]storedVoice, error) {
	if store.dir == "" {
		return nil, nil
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	entries, err := os.ReadDir(store.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	voices := make([]storedVoice, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		voice, err := store.read(strings.TrimSuffix(entry.Name(), ".json"))
		if errors.Is(err, errVoiceNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		voices = append(voices, voice)
	}
	slices.SortFunc(voices, func(a, b storedVoice) int { return b.CreateTime.Compare(a.CreateTime) })
	return voices, nil
}

// validVoiceID 判断声音 ID 格式有效且不含路径分隔符
func validVoiceID(id string) bool {
	suffix, local := strings.CutPrefix(id, "voice_")
	if !local || len(suffix) != 16 {
		return false
	}
	_, err := hex.DecodeString(suffix)
	return err == nil
}

// read 读取一个自定义声音，调用方须持有 store.mu
func (store *voiceStore) read(id string) (storedVoice, error) {
	var voice storedVoice
	if !validVoiceID(id) {
		return voice, errVoiceNotFound
	}
	data, err := os.ReadFile(filepath.Join(store.dir, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return voice, errVoiceNotFound
	}
	if err != nil {
		return voice, err
	}
	return voice, json.Unmarshal(data, &voice)
}

// get 读取一个自定义声音，可选返回试听音频
func (store *voiceStore) get(id string, withSample bool) (storedVoice, []byte, error) {
	if store == nil || store.dir == "" {
		return storedVoice{}, nil, errVoiceNotFound
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	voice, err := store.read(id)
	if err != nil || !withSample {
		return voice, nil, err
	}
	data, err := os.ReadFile(filepath.Join(store.dir, id+".wav"))
	if errors.Is(err, os.ErrNotExist) {
		return storedVoice{}, nil, errVoiceNotFound
	}
	return voice, data, err
}

// save 写入一个自定义声音与它的试听音频
func (store *voiceStore) save(ctx context.Context, voice storedVoice, sample []byte) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if store.dir == "" || !validVoiceID(voice.ID) {
		return errVoiceNotFound
	}
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(voice, "", "  ")
	if err != nil {
		return err
	}
	// Publish metadata last so only complete voices are visible after a restart.
	file, err := os.CreateTemp(store.dir, ".voice-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	wav := filepath.Join(store.dir, voice.ID+".wav")
	audio, err := os.OpenFile(wav, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = audio.Write(sample)
	if err := errors.Join(err, audio.Close()); err != nil {
		_ = os.Remove(wav)
		return err
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(wav)
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(store.dir, voice.ID+".json")); err != nil {
		_ = os.Remove(wav)
		return err
	}
	return nil
}

// remove 删除一个自定义声音
func (store *voiceStore) remove(id string) error {
	if store.dir == "" || !validVoiceID(id) {
		return errVoiceNotFound
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := os.Remove(filepath.Join(store.dir, id+".json")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errVoiceNotFound
		}
		return err
	}
	if err := os.Remove(filepath.Join(store.dir, id+".wav")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
