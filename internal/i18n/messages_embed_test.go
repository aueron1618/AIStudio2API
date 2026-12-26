//go:build !bundle_resources

package i18n

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"testing"
)

func TestEmbeddedMessageCatalogs(t *testing.T) {
	for _, locale := range Locales {
		if locale == Source {
			continue
		}
		t.Run(locale, func(t *testing.T) {
			name := "messages/" + locale + ".json"
			source, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			data, ok := Messages(locale)
			if !ok || !bytes.Equal(data, source) {
				t.Fatalf("embedded catalog does not match %s", name)
			}
			packed, ok := MessagesGzip(locale)
			if !ok {
				t.Fatal("gzip catalog is unavailable")
			}
			reader, err := gzip.NewReader(bytes.NewReader(packed))
			if err != nil {
				t.Fatal(err)
			}
			expanded, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(expanded, source) {
				t.Fatalf("gzip catalog does not expand to %s", name)
			}
			if cached, ok := MessagesGzip(locale); !ok || !bytes.Equal(cached, packed) {
				t.Fatal("cached gzip catalog changed")
			}
			var table map[string]string
			if err := json.Unmarshal(data, &table); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"账户任务已取消", "当前平台不支持枚举进程", "引用缺少网址", "校验高压缩整包失败: 摘要不匹配", "正在处理请求", "账户的浏览器窗口已被关闭"} {
				if want := table[key]; want == "" || Translate(locale, key) != want {
					t.Errorf("missing or unreachable translation for %q", key)
				}
			}
			for _, key := range []string{"模型没有使用回复工具", "WebDriver BiDi 读取失败: %w", "%w: Live 的指令与对话轮只支持文本 part"} {
				if _, ok := table[key]; ok {
					t.Errorf("retired message still present: %q", key)
				}
			}
		})
	}
}
