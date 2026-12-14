package handler

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRTPProxyRewrittenPathFromVercelRoute(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/rtp_stream_proxy?rtp_path=rtp-1/manifest.mpd", nil)
	if got := rtpProxyRequestPath(r); got != "/api/streams/rtp/rtp-1/manifest.mpd" {
		t.Fatalf("rtpProxyRequestPath() = %q", got)
	}
}

func TestIOLM3UHeadersAreHiddenBehindEncryptedProxyURLs(t *testing.T) {
	t.Setenv("CONFIG_ENCRYPTION_KEY", "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	playlist := `#EXTM3U
#EXTINF:-1 group-title="TV",IOL Channel
#EXTVLCOPT:http-user-agent=Mozilla/5.0 (Android 13; Mobile)
#EXTVLCOPT:http-origin=https://tviplayer.iol.pt
#EXTVLCOPT:http-referrer=https://tviplayer.iol.pt/
https://video-auth1.iol.pt/live/manifest.m3u8?access_token=secret-value
`
	streams := parseM3UStreams(playlist)
	if len(streams) != 1 || streams[0].RequestHeaders == nil || !validIOLRequestHeaders(*streams[0].RequestHeaders) {
		t.Fatal("expected the M3U request headers to be captured")
	}
	public := browserSafeStreams(streams)
	if strings.Contains(public[0].URL, "video-auth1.iol.pt") || strings.Contains(public[0].URL, "secret-value") || !strings.HasPrefix(public[0].URL, "/api/streams/hls/") {
		t.Fatal("upstream URL should be hidden behind the authenticated proxy")
	}
	parsed, err := url.Parse(public[0].URL)
	if err != nil {
		t.Fatal("proxy URL should be valid")
	}
	payload, err := decodeHLSProxyToken(strings.TrimPrefix(parsed.Path, "/api/streams/hls/"))
	if err != nil || payload.URL != "https://video-auth1.iol.pt/live/manifest.m3u8?access_token=secret-value" || payload.Headers.Referer != "https://tviplayer.iol.pt/" {
		t.Fatal("encrypted proxy token should preserve the upstream playback request")
	}
	if public[0].RequestHeaders != nil {
		t.Fatal("request headers must not be serialized to the browser")
	}
}

func TestRewriteHLSManifestProxiesRelativeAssets(t *testing.T) {
	t.Setenv("CONFIG_ENCRYPTION_KEY", "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	base, _ := url.Parse("https://video-auth1.iol.pt/live/chunks.m3u8?access_token=secret-value")
	headers := streamRequestHeaders{UserAgent: "Mozilla/5.0 (Android 13; Mobile)", Origin: "https://tviplayer.iol.pt", Referer: "https://tviplayer.iol.pt/"}
	manifest := []byte("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"keys/key.bin\"\n#EXTINF:4,\nsegment.ts\n")
	rewritten, err := rewriteHLSManifest(manifest, base, headers)
	rewrittenText := string(rewritten)
	if err != nil || strings.Contains(rewrittenText, "video-auth1.iol.pt") || strings.Contains(rewrittenText, "secret-value") || !strings.Contains(rewrittenText, `URI="/api/streams/hls/`) {
		t.Fatal("manifest URIs should be proxied without exposing source URLs or tokens")
	}
	start := strings.Index(rewrittenText, "/api/streams/hls/") + len("/api/streams/hls/")
	end := strings.IndexAny(rewrittenText[start:], "\"\n")
	if start < len("/api/streams/hls/") || end < 0 {
		t.Fatal("rewritten manifest should contain an opaque proxy token")
	}
	asset, err := decodeHLSProxyToken(rewrittenText[start : start+end])
	if err != nil || !strings.Contains(asset.URL, "access_token=secret-value") {
		t.Fatal("relative manifest asset should inherit the signed query internally")
	}
}

func TestParseM3UStreamsOnlyKeepsSupportedHTTPSForTV(t *testing.T) {
	playlist := `#EXTM3U
#EXTINF:-1 group-title="TV" tvg-name="Channel One" tvg-logo="https://cdn.example/logo.png",Channel One HD
#EXTVLCOPT:http-referrer=https://example.com
https://cdn.example/channel/index.m3u8?token=abc
#EXTINF:-1 group-title="Rádios",Radio One
https://cdn.example/radio/live.m3u8
#EXTINF:-1 group-title="TV",MPEG DASH Channel
https://cdn.example/channel/manifest.mpd
#EXTINF:-1 group-title="TV",Insecure Channel
http://cdn.example/channel/live.m3u8
#EXTINF:-1 group-title="TV",Channel Two
https://cdn.example/channel/two.m3u8
`
	got := parseM3UStreams(playlist)
	if len(got) != 2 {
		t.Fatalf("expected two HTTPS TV HLS streams, got %+v", got)
	}
	if got[0].Name != "Channel One HD" || got[0].URL != "https://cdn.example/channel/index.m3u8?token=abc" || got[0].Logo != "https://cdn.example/logo.png" {
		t.Fatalf("unexpected first stream: %+v", got[0])
	}
	if got[1].Name != "Channel Two" || got[1].Logo != "" {
		t.Fatalf("unexpected second stream: %+v", got[1])
	}
}

func TestParseM3UStreamsIncludesAllRTPAndMarksDRM(t *testing.T) {
	playlist := `#EXTM3U
#EXTINF:-1 group-title="TV",RTP 1
#KODIPROP:inputstream.adaptive.drm_legacy=org.w3.clearkey|000102030405060708090a0b0c0d0e0f:101112131415161718191a1b1c1d1e1f
https://streaming-live.rtp.pt/liverepeater/rtpClean1HD.smil/manifest.mpd
#EXTINF:-1 group-title="TV",RTP 2
#KODIPROP:inputstream.adaptive.drm_legacy=org.w3.clearkey|000102030405060708090a0b0c0d0e0f:101112131415161718191a1b1c1d1e1f
https://streaming-live.rtp.pt/liverepeater/rtpClean2HD.smil/manifest.mpd
#EXTINF:-1 group-title="TV",RTP Açores
#KODIPROP:inputstream.adaptive.drm_legacy=org.w3.clearkey|000102030405060708090a0b0c0d0e0f:101112131415161718191a1b1c1d1e1f
https://streaming-live.rtp.pt/liverepeater/rtpacoresHD.smil/manifest.mpd
#EXTINF:-1 group-title="TV",RTP Notícias
https://streaming-live.rtp.pt/livetvhlsDVR/rtpnHDdvr.smil/manifest.mpd
#EXTINF:-1 group-title="TV",RTP Memória
https://streaming-live.rtp.pt/liverepeater/rtpmem.smil/manifest.mpd
#EXTINF:-1 group-title="TV",RTP Madeira
https://streaming-live.rtp.pt/liverepeater/rtpmadeira.smil/manifest.mpd
#EXTINF:-1 group-title="TV",RTP África
https://streaming-live.rtp.pt/liverepeater/rtpafrica.smil/manifest.mpd
#EXTINF:-1 group-title="TV",RTP Mundo
https://streaming-live.rtp.pt/liverepeater/rtpi.smil/manifest.mpd
#EXTINF:-1 group-title="TV",Unapproved DASH
https://media.example/channel/manifest.mpd
`
	got := parseM3UStreams(playlist)
	want := []struct {
		name        string
		format      string
		slug        string
		externalURL string
	}{
		{"RTP 1", "drm", "rtp-1", "https://www.rtp.pt/play/direto/rtp1"},
		{"RTP 2", "drm", "rtp-2", "https://www.rtp.pt/play/direto/rtp2"},
		{"RTP Notícias", "dash", "rtp-noticias", ""},
		{"RTP Memória", "dash", "rtp-memoria", ""},
		{"RTP Açores", "dash", "rtp-acores", ""},
		{"RTP Madeira", "dash", "rtp-madeira", ""},
		{"RTP África", "dash", "rtp-africa", ""},
		{"RTP Mundo", "dash", "rtp-mundo", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("expected all eight RTP TV streams, got %+v", got)
	}
	for i, expected := range want {
		if got[i].Name != expected.name || got[i].Format != expected.format || got[i].ExternalURL != expected.externalURL {
			t.Fatalf("stream %d = %+v, want %s with format %s", i, got[i], expected.name, expected.format)
		}
		if expected.slug != "" && got[i].URL != "/api/streams/rtp/"+expected.slug+"/manifest.mpd" {
			t.Fatalf("stream %s has unexpected proxy URL %q", expected.name, got[i].URL)
		}
		if expected.format == "drm" && (got[i].URL == "" || len(got[i].ClearKeys) != 1) {
			t.Fatalf("DRM stream %s should use the authenticated proxy and include parsed ClearKey data: %+v", expected.name, got[i])
		}
		if expected.name == "RTP Açores" && len(got[i].ClearKeys) != 0 {
			t.Fatalf("RTP Açores manifest is clear DASH; stale playlist key metadata should not be forwarded")
		}
	}
}

func TestParseLegacyClearKeyUsesBase64URLWithoutPadding(t *testing.T) {
	keyID, key, ok := parseLegacyClearKey("#KODIPROP:inputstream.adaptive.drm_legacy=org.w3.clearkey|000102030405060708090a0b0c0d0e0f:101112131415161718191a1b1c1d1e1f")
	if !ok || keyID != "AAECAwQFBgcICQoLDA0ODw" || key != "EBESExQVFhcYGRobHB0eHw" {
		t.Fatalf("unexpected ClearKey decode: %q %q %t", keyID, key, ok)
	}
	if _, _, ok := parseLegacyClearKey("#KODIPROP:inputstream.adaptive.drm_legacy=org.w3.clearkey|not-a-key"); ok {
		t.Fatal("malformed ClearKey metadata must be rejected")
	}
}

func TestAddRTPProxyBaseURL(t *testing.T) {
	manifest := []byte(`<?xml version="1.0"?><MPD type="dynamic"><Period><SegmentTemplate media="segment_$Time$.m4s"/></Period></MPD>`)
	got, err := addRTPProxyBaseURL(manifest, "rtp-memoria")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `<?xml version="1.0"?><MPD type="dynamic"><BaseURL>/api/streams/rtp/rtp-memoria/</BaseURL><Period><SegmentTemplate media="segment_$Time$.m4s"/></Period></MPD>` {
		t.Fatalf("unexpected rewritten manifest: %s", got)
	}
}

func TestRTPDASHAssetAllowList(t *testing.T) {
	for _, asset := range []string{
		"segment_ctvideo_cfm4s_ridp0va0br2500000_cs12345_mpd.m4s",
		"segment_ctaudio_cfm4s_ridp0aa0br40000_cinit_mpd.m4s",
	} {
		if !rtpDASHAssetRe.MatchString(asset) {
			t.Errorf("valid RTP DASH segment %q was rejected", asset)
		}
	}
	for _, asset := range []string{"../manifest.mpd", "license.key", "segment.m4s", "segment_ctvideo_cfm4s_rid1_cs1_mpd.m4s?x=y"} {
		if rtpDASHAssetRe.MatchString(asset) {
			t.Errorf("unexpectedly allowed RTP DASH asset %q", asset)
		}
	}
}

func TestFirstM3UVariantResolvesRelativeURL(t *testing.T) {
	body := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=2000000\n../live/720.m3u8?token=abc\n"
	got := firstM3UVariant("https://media.example/master/master.m3u8", body)
	want := "https://media.example/live/720.m3u8?token=abc"
	if got != want {
		t.Fatalf("firstM3UVariant() = %q, want %q", got, want)
	}
}

func TestParseM3UStreamsPrioritizesKnownHLSChannels(t *testing.T) {
	playlist := `#EXTM3U
#EXTINF:-1 group-title="TV",CNN Portugal
https://cdn.example/cnn.m3u8
#EXTINF:-1 group-title="TV",TVI Internacional
https://cdn.example/tvi-int.m3u8
#EXTINF:-1 group-title="TV",TVI
https://cdn.example/tvi.m3u8
#EXTINF:-1 group-title="TV",V+ TVI
https://cdn.example/vmais.m3u8
#EXTINF:-1 group-title="TV",Other
https://cdn.example/other.m3u8
`
	got := parseM3UStreams(playlist)
	want := []string{"TVI", "CNN Portugal", "TVI Internacional", "V+ TVI", "Other"}
	if len(got) != len(want) {
		t.Fatalf("unexpected prioritized stream count: %+v", got)
	}
	for i := range want {
		if got[i].Name != want[i] {
			t.Fatalf("stream %d = %q, want %q", i, got[i].Name, want[i])
		}
	}
}
