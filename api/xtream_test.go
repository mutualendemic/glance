package handler

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestXtreamDeriveStreamBaseFromProviderServerInfo(t *testing.T) {
	base, _ := url.Parse("https://iptv.example:8443")
	cfg := xtreamConfig{base: base, username: "user", password: "pass"}
	body := []byte(`{"server_info":{"url":"iptv.example","port":"8088","https_port":"8443","server_protocol":"http"}}`)
	got := xtreamDeriveStreamBase(cfg, body)
	if got.Scheme != "http" || got.Host != "iptv.example:8088" {
		t.Fatalf("provider stream port was not applied: %s", got)
	}

	body = []byte(`{"server_info":{"url":"other.example","port":"8088","server_protocol":"http"}}`)
	got = xtreamDeriveStreamBase(cfg, body)
	if got.String() != base.String() {
		t.Fatalf("unexpected host from untrusted server info: %s", got)
	}
}

func TestXtreamStreamURLBuildsDirectProviderURL(t *testing.T) {
	base, _ := url.Parse("https://iptv.example:8443/panel/")
	cfg := xtreamConfig{base: base, username: "demo-user", password: "secret-pass", streamFormat: "m3u8"}
	streamURL := xtreamStreamURL(cfg, "12345")
	if streamURL.Path != "/panel/live/demo-user/secret-pass/12345.m3u8" {
		t.Fatalf("unexpected stream path: %q", streamURL.Path)
	}
	if streamURL.Host != "iptv.example:8443" || streamURL.RawQuery != "" {
		t.Fatalf("unexpected stream URL metadata: %s", streamURL)
	}
}

func TestLoadXtreamConfigDefaultsToHLS(t *testing.T) {
	t.Setenv("XTREAM_BASE_URL", "https://iptv.example:8443")
	t.Setenv("XTREAM_USERNAME", "demo-user")
	t.Setenv("XTREAM_PASSWORD", "secret-pass")
	t.Setenv("XTREAM_STREAM_FORMAT", "")
	cfg, configured := loadXtreamConfig()
	if !configured || cfg.streamFormat != "m3u8" {
		t.Fatalf("expected default HLS format, got configured=%t format=%q", configured, cfg.streamFormat)
	}
}

func TestXtreamRedirectHostPublicIPValidation(t *testing.T) {
	if xtreamPublicIP(net.ParseIP("127.0.0.1")) || xtreamPublicIP(net.ParseIP("10.0.0.1")) {
		t.Fatal("private addresses must not be accepted as automatic media redirects")
	}
	if !xtreamPublicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("a public address should be accepted as a media redirect")
	}
}

func TestXtreamStreamURLUsesExtensionlessPathForTS(t *testing.T) {
	base, _ := url.Parse("https://iptv.example/panel")
	cfg := xtreamConfig{base: base, username: "demo-user", password: "secret-pass", streamFormat: "ts"}
	streamURL := xtreamStreamURL(cfg, "12345")
	if streamURL.Path != "/panel/demo-user/secret-pass/12345" {
		t.Fatalf("unexpected TS stream path: %q", streamURL.Path)
	}
}

func TestXtreamSafeIconDoesNotExposeCredentials(t *testing.T) {
	base, _ := url.Parse("https://iptv.example")
	cfg := xtreamConfig{base: base, username: "private-user", password: "private-pass"}
	if got := xtreamSafeIcon("https://iptv.example/logo.png?username=private-user&password=private-pass", cfg); got != "" {
		t.Fatalf("icon containing credentials was not suppressed: %q", got)
	}
	if got := xtreamSafeIcon("https://cdn.example/logo.png", cfg); got != "https://cdn.example/logo.png" {
		t.Fatalf("safe icon URL changed: %q", got)
	}
}

func TestXtreamDecodeTextAcceptsPlainAndBase64Values(t *testing.T) {
	if got := xtreamDecodeText("News tonight"); got != "News tonight" {
		t.Fatalf("plain text changed: %q", got)
	}
	if got := xtreamDecodeText("TmV3cyB0b25pZ2h0"); got != "News tonight" {
		t.Fatalf("base64 text not decoded: %q", got)
	}
}

func TestXtreamHandlerServesNormalizedCategoriesChannelsAndEPG(t *testing.T) {
	t.Setenv("VERCEL", "")
	t.Setenv("GLANCE_PASSCODE", "")
	t.Setenv("XTREAM_USERNAME", "private-user")
	t.Setenv("XTREAM_PASSWORD", "private-pass")
	t.Setenv("XTREAM_STREAM_FORMAT", "m3u8")
	originalStreamClient := xtreamStreamClient
	xtreamStreamClient = &http.Client{Timeout: time.Second}
	defer func() { xtreamStreamClient = originalStreamClient }()
	var mediaRequests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/live/") {
			mediaRequests.Add(1)
			if strings.HasSuffix(r.URL.Path, ".m3u8") {
				w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
				_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:4,\nsegment.ts\n"))
				return
			}
			w.Header().Set("Content-Type", "video/mp2t")
			_, _ = w.Write([]byte("test-ts-segment"))
			return
		}
		if r.URL.Path != "/player_api.php" || r.URL.Query().Get("username") != "private-user" || r.URL.Query().Get("password") != "private-pass" {
			http.Error(w, "unexpected provider request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("action") {
		case "get_live_categories":
			_, _ = w.Write([]byte(`[{"category_id":"1","category_name":"Portugal"}]`))
		case "get_live_streams":
			_, _ = w.Write([]byte(`[{"stream_id":123,"name":"RTP 1","category_id":1,"num":7,"stream_icon":"https://iptv.example/rtp.png"}]`))
		case "get_short_epg":
			_, _ = w.Write([]byte(`{"epg_listings":[{"title":"TmV3cyBub3c=","description":"","start":"2025-01-01 10:00:00","end":"2025-01-01 11:00:00","start_timestamp":"1735725600","stop_timestamp":"1735729200"}]}`))
		case "get_simple_data_table":
			_, _ = w.Write([]byte(`[{"title":"TmV3cyBub3c=","start":"2025-01-01 10:00:00","end":"2025-01-01 11:00:00"},{"title":"TmV4dCBzaG93","start":"2025-01-01 11:00:00","end":"2025-01-01 12:00:00"}]`))
		case "":
			_, _ = w.Write([]byte(`{}`))
		default:
			http.Error(w, "unexpected action", http.StatusBadRequest)
		}
	}))
	defer provider.Close()
	t.Setenv("XTREAM_BASE_URL", provider.URL)

	call := func(query string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/api/xtream?"+query, nil)
		XtreamHandler(recorder, request)
		return recorder
	}

	categories := call("action=categories")
	if categories.Code != http.StatusOK || !strings.Contains(categories.Body.String(), `"categoryName":"Portugal"`) {
		t.Fatalf("unexpected categories response: %d %s", categories.Code, categories.Body.String())
	}
	if categories.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("expected private no-store response, got %q", categories.Header().Get("Cache-Control"))
	}

	channels := call("action=channels&category_id=1")
	var channelRows []XtreamChannel
	if channels.Code != http.StatusOK || json.Unmarshal(channels.Body.Bytes(), &channelRows) != nil || len(channelRows) != 1 {
		t.Fatalf("unexpected channels response: %d %s", channels.Code, channels.Body.String())
	}
	expectedProxyURL := "/api/xtream?action=stream&stream_id=123"
	if channelRows[0].StreamID != "123" || channelRows[0].StreamURL != expectedProxyURL {
		t.Fatalf("unexpected proxied channel URL: %+v", channelRows[0])
	}
	if strings.Contains(channels.Body.String(), "private-pass") {
		t.Fatal("proxied channel URL should not expose provider credentials")
	}
	if mediaRequests.Load() != 0 {
		t.Fatalf("provider media should not be fetched until playback starts, got %d", mediaRequests.Load())
	}

	stream := call("action=stream&stream_id=123")
	if stream.Code != http.StatusOK || !strings.Contains(stream.Body.String(), "resource=") || strings.Contains(stream.Body.String(), "segment.ts") {
		t.Fatalf("expected an HLS playlist with rewritten segment URL, got %d %s", stream.Code, stream.Body.String())
	}
	var segmentURL string
	for _, line := range strings.Split(stream.Body.String(), "\n") {
		if strings.Contains(line, "action=stream") {
			segmentURL = line
			break
		}
	}
	parsedSegmentURL, err := url.Parse(segmentURL)
	if err != nil || segmentURL == "" {
		t.Fatalf("invalid rewritten segment URL %q: %v", segmentURL, err)
	}
	segment := call("action=stream&resource=" + url.QueryEscape(parsedSegmentURL.Query().Get("resource")))
	if segment.Code != http.StatusOK || segment.Body.String() != "test-ts-segment" || mediaRequests.Load() != 2 {
		t.Fatalf("proxied segment failed: status=%d body=%q upstreamRequests=%d", segment.Code, segment.Body.String(), mediaRequests.Load())
	}

	epg := call("action=epg&stream_id=123")
	var programs []XtreamProgram
	if epg.Code != http.StatusOK || json.Unmarshal(epg.Body.Bytes(), &programs) != nil || len(programs) != 1 {
		t.Fatalf("unexpected EPG response: %d %s", epg.Code, epg.Body.String())
	}
	if programs[0].Title != "News now" || programs[0].StartTimestamp != "1735725600" {
		t.Fatalf("unexpected normalized EPG program: %+v", programs[0])
	}

	fullEPG := call("action=epg&stream_id=123&full=1")
	if fullEPG.Code != http.StatusOK || json.Unmarshal(fullEPG.Body.Bytes(), &programs) != nil || len(programs) != 2 || programs[1].Title != "Next show" {
		t.Fatalf("unexpected full EPG response: %d %s", fullEPG.Code, fullEPG.Body.String())
	}
}
