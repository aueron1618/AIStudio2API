package chromeauth

import (
	"bytes"
	"slices"
	"testing"

	"github.com/Mag1cFall/fhttp/http2"
	tls "github.com/bogdanfinn/utls"
)

func TestChrome157ClientHelloPreservesProtocolShape(t *testing.T) {
	hello := chrome157ClientHello()
	if hello.Client != "Chrome" || hello.Version != "157" || hello.SpecFactory == nil {
		t.Fatalf("unexpected Chrome 157 ClientHelloID: %+v", hello)
	}
	if !slices.Equal(chromeHTTP2SettingsOrder, []http2.SettingID{
		http2.SettingHeaderTableSize,
		http2.SettingEnablePush,
		http2.SettingInitialWindowSize,
		http2.SettingMaxHeaderListSize,
	}) {
		t.Fatalf("unexpected Chrome HTTP/2 settings order: %v", chromeHTTP2SettingsOrder)
	}
	if !slices.Equal(chromePseudoHeaderOrder, []string{":method", ":authority", ":scheme", ":path"}) {
		t.Fatalf("unexpected Chrome HTTP/2 pseudo-header order: %v", chromePseudoHeaderOrder)
	}
	for range 2 {
		spec, err := hello.SpecFactory()
		if err != nil {
			t.Fatal(err)
		}
		signatures, anchors := false, false
		for _, extension := range spec.Extensions {
			switch extension := extension.(type) {
			case *tls.SignatureAlgorithmsExtension:
				signatures = true
				algorithms := extension.SupportedSignatureAlgorithms
				if len(algorithms) < 4 || algorithms[0]&0x0f0f != 0x0a0a || !slices.Equal(algorithms[1:4], []tls.SignatureScheme{0x0904, 0x0905, 0x0906}) {
					t.Fatalf("invalid Chrome 157 signature algorithms: %x", algorithms)
				}
			case *tls.GenericExtension:
				if extension.Id == 0xca34 {
					anchors = bytes.Equal(extension.Data, chromeTrustAnchors)
				}
			}
		}
		if !signatures || !anchors {
			t.Fatalf("missing Chrome 157 TLS extensions: signatures=%v anchors=%v", signatures, anchors)
		}
	}
}
