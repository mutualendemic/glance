package handler

import (
	"testing"
)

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
		url         string
		externalURL string
	}{
		{"RTP 1", "drm", "https://streaming-live.rtp.pt/liverepeater/rtpClean1HD.smil/manifest.mpd", "https://www.rtp.pt/play/direto/rtp1"},
		{"RTP 2", "drm", "https://streaming-live.rtp.pt/liverepeater/rtpClean2HD.smil/manifest.mpd", "https://www.rtp.pt/play/direto/rtp2"},
		{"RTP Notícias", "dash", "https://streaming-live.rtp.pt/livetvhlsDVR/rtpnHDdvr.smil/manifest.mpd", ""},
		{"RTP Memória", "dash", "https://streaming-live.rtp.pt/liverepeater/rtpmem.smil/manifest.mpd", ""},
		{"RTP Açores", "dash", "https://streaming-live.rtp.pt/liverepeater/rtpacoresHD.smil/manifest.mpd", ""},
		{"RTP Madeira", "dash", "https://streaming-live.rtp.pt/liverepeater/rtpmadeira.smil/manifest.mpd", ""},
		{"RTP África", "dash", "https://streaming-live.rtp.pt/liverepeater/rtpafrica.smil/manifest.mpd", ""},
		{"RTP Mundo", "dash", "https://streaming-live.rtp.pt/liverepeater/rtpi.smil/manifest.mpd", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("expected all eight RTP TV streams, got %+v", got)
	}
	for i, expected := range want {
		if got[i].Name != expected.name || got[i].Format != expected.format || got[i].URL != expected.url || got[i].ExternalURL != expected.externalURL {
			t.Fatalf("stream %d = %+v, want %s with direct URL %s", i, got[i], expected.name, expected.url)
		}
		if expected.format == "drm" && len(got[i].ClearKeys) != 1 {
			t.Fatalf("DRM stream %s should include parsed ClearKey data for browser playback: %+v", expected.name, got[i])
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
