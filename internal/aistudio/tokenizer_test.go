package aistudio

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestSegmentedTokenizerMatchesWholeEncodingAndIdleRebuild(t *testing.T) {
	// Counts from go-sentencepiece v0.7.1 Encode on the same Gemma 3 model.
	cases := []struct {
		text string
		want int64
	}{
		{"", 0},
		{"one two three", 3},
		{"  leading and trailing  ", 5},
		{"<b> </b>", 3},
		{"literal \u2581 spaces \u2581  next", 5},
		{"tabs\tand\nnewlines \r\nremain", 9},
		{"\u4e2d\u6587 \u7b80\u4f53 \u4e2d\u6587", 5},
		{"emoji \U0001f600 and punctuation > </", 6},
		{strings.Repeat("repeated long text <b> </b> \u2581 spaces ", 64), 577},
		{"x<mask>[multimodal]<unused42>y", 5},
		{"<bos><unk><0x41>", 10},
		{"\U0010ffff", 4},
		{"\xff\x80\U0010ffff", 6},
		{"aaaaaaaaaaaaaaaaa", 3},
		{"hello world", 2},
		{"\u4f60\u597d\uff0c\u4e16\u754c\uff01", 4},
		{"code\n\treturn 42; \U0001f98a", 10},
	}
	checkLocal := func(phase string) {
		t.Helper()
		for _, tc := range cases {
			if got := localTextTokens(tc.text); got != tc.want {
				t.Errorf("%s count for %q = %d, want %d", phase, tc.text, got, tc.want)
			}
		}
	}
	clearTokenizerCountCaches()
	bpe := tokenizerState.acquire()
	for _, tc := range cases {
		if got := int64(bpe.Count(tc.text)); got != tc.want {
			t.Errorf("whole count for %q = %d, want %d", tc.text, got, tc.want)
		}
	}
	checkLocal("segmented")
	if ReleaseIdleTokenizer(time.Now().Add(time.Second)) {
		t.Error("idle release dropped a tokenizer still in use")
	}
	tokenizerState.release()
	if !ReleaseIdleTokenizer(time.Now()) {
		t.Fatal("idle tokenizer was not released")
	}
	checkLocal("cached")
	if ReleaseIdleTokenizer(time.Now()) {
		t.Fatal("count cache hits reloaded the tokenizer")
	}
	clearTokenizerCountCaches()
	checkLocal("rebuilt")
	tokenizerState.mu.Lock()
	users := tokenizerState.users
	tokenizerState.mu.Unlock()
	if users != 0 {
		t.Fatalf("tokenizer retained %d active users after counting", users)
	}
}

func TestCompactBPEMatchesForkCorpus(t *testing.T) {
	bpe := tokenizerState.acquire()
	defer tokenizerState.release()
	t.Cleanup(clearTokenizerCountCaches)
	var counts []byte
	check := func(text string) {
		whole := bpe.Count(text)
		if got := localTextTokens(text); got != int64(whole) {
			t.Fatalf("segmented count for %q = %d, whole count = %d", text, got, whole)
		}
		counts = binary.AppendUvarint(counts, uint64(whole))
	}
	for id := range bpe.offs {
		check(strings.ReplaceAll(bpe.piece(uint32(id)), "\u2581", " "))
	}
	atoms := []string{"a", "aa", "x", " ", "  ", "\u2581", ">", "</", "\\", "\r\n", "\t", "<mask>", "[multimodal]", "\u4e2d", "\U0010ffff", "\xff"}
	for _, a := range atoms {
		for _, b := range atoms {
			for _, c := range atoms {
				check(a + b + c)
			}
		}
	}
	// SHA-256 of the uvarint counts from go-sentencepiece v0.7.1 in this order.
	const want = "5fbdd8b7a6b1780e6acbbaa84b2e99410c7c6db011aaa1ff6d9f997ff9760590"
	if got := fmt.Sprintf("%x", sha256.Sum256(counts)); got != want {
		t.Fatalf("fork corpus count digest = %s, want %s", got, want)
	}
}

func TestTokenizerConcurrentAcquireAndIdleExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var cache tokenizerCache
		leases := make(chan *compactBPE, 2)
		for range 2 {
			go func() { leases <- cache.acquire() }()
		}
		first := <-leases
		if <-leases != first {
			t.Fatal("concurrent cold counts loaded different tokenizers")
		}
		cache.release()
		if cache.releaseBefore(time.Now().Add(time.Hour)) {
			t.Fatal("the first release evicted the second user's tokenizer")
		}
		cache.release()
		time.Sleep(tokenizerIdleTimeout / 2)
		if cache.acquire() != first {
			t.Fatal("tokenizer was evicted before its idle deadline")
		}
		time.Sleep(tokenizerIdleTimeout)
		synctest.Wait()
		if cache.acquire() != first {
			t.Fatal("idle timer evicted a tokenizer still in use")
		}
		cache.release()
		cache.release()
		time.Sleep(tokenizerIdleTimeout - time.Nanosecond)
		synctest.Wait()
		cache.mu.Lock()
		retained := cache.bpe == first
		cache.mu.Unlock()
		if !retained {
			t.Fatal("idle timeout was not measured from the final release")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		cache.mu.Lock()
		defer cache.mu.Unlock()
		if cache.bpe != nil || cache.timer != nil {
			t.Fatal("idle timer did not release the tokenizer")
		}
	})
}

func clearTokenizerCountCaches() {
	tokenCountCache.Lock()
	clear(tokenCountCache.entries)
	tokenCountCache.order.Init()
	tokenCountCache.Unlock()
	tokenSegments.Lock()
	clear(tokenSegments.current)
	tokenSegments.previous = nil
	tokenSegments.Unlock()
}
