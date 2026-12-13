package handler

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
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

func TestXtreamStreamURLKeepsCredentialsServerSide(t *testing.T) {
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

func TestXtreamRewritePlaylistUsesEncryptedOpaqueAssetTokens(t *testing.T) {
	base, _ := url.Parse("https://iptv.example:8443")
	cfg := xtreamConfig{base: base, username: "demo-user", password: "secret-pass"}
	playlistURL := xtreamStreamURL(cfg, "12345")
	playlist := []byte("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin?token=abc\"\nsegment001.ts\n/sub/variant.m3u8\n")

	rewritten, err := xtreamRewritePlaylist(cfg, playlistURL, playlist)
	if err != nil {
		t.Fatal(err)
	}
	text := string(rewritten)
	if strings.Contains(text, cfg.username) || strings.Contains(text, cfg.password) {
		t.Fatalf("rewritten playlist leaked account credentials: %s", text)
	}
	matches := strings.Count(text, "/api/xtream?action=asset&token=")
	if matches != 3 {
		t.Fatalf("expected 3 proxied asset URLs, got %d: %s", matches, text)
	}

	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "/api/xtream?") {
			continue
		}
		proxyURL, err := url.Parse(line)
		if err != nil {
			t.Fatal(err)
		}
		token := proxyURL.Query().Get("token")
		if token == "" || strings.Contains(token, cfg.username) || strings.Contains(token, cfg.password) {
			t.Fatalf("asset token is missing or exposes credentials: %q", token)
		}
		assetURL, err := xtreamOpenAsset(cfg, token)
		if err != nil {
			t.Fatal(err)
		}
		if assetURL.Host != base.Host {
			t.Fatalf("asset token escaped provider host: %s", assetURL)
		}
	}
}

func TestXtreamRejectsExpiredAndTamperedAssetTokens(t *testing.T) {
	base, _ := url.Parse("https://iptv.example")
	cfg := xtreamConfig{base: base, username: "user", password: "password"}
	token, err := xtreamSealAsset(cfg, xtreamStreamURL(cfg, "7"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := xtreamOpenAsset(cfg, token+"tampered"); err == nil {
		t.Fatal("tampered asset token should be rejected")
	}
	otherCfg := cfg
	otherCfg.password = "different"
	if _, err := xtreamOpenAsset(otherCfg, token); err == nil {
		t.Fatal("asset token sealed with another account should be rejected")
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

func TestXtreamHandlerFollowsAllowlistedTSRedirect(t *testing.T) {
	t.Setenv("VERCEL", "")
	t.Setenv("GLANCE_PASSCODE", "")
	t.Setenv("XTREAM_USERNAME", "private-user")
	t.Setenv("XTREAM_PASSWORD", "private-pass")
	t.Setenv("XTREAM_STREAM_FORMAT", "ts")
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte("redirected-mpeg-ts"))
	}))
	defer media.Close()
	mediaHost := strings.TrimPrefix(media.URL, "http://")
	t.Setenv("XTREAM_REDIRECT_HOSTS", mediaHost)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/live/private-user/private-pass/123" || r.URL.Path == "/private-user/private-pass/123" {
			http.Redirect(w, r, media.URL+"/live.ts", http.StatusFound)
			return
		}
		if r.URL.Path == "/player_api.php" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer provider.Close()
	t.Setenv("XTREAM_BASE_URL", provider.URL)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/xtream?action=stream&stream_id=123", nil)
	XtreamHandler(recorder, request)
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "video/mp2t" || recorder.Body.String() != "redirected-mpeg-ts" {
		t.Fatalf("unexpected redirected TS response: %d %q %q", recorder.Code, recorder.Header().Get("Content-Type"), recorder.Body.String())
	}
}

func TestXtreamHandlerProxiesExtensionlessTS(t *testing.T) {
	t.Setenv("VERCEL", "")
	t.Setenv("GLANCE_PASSCODE", "")
	t.Setenv("XTREAM_USERNAME", "private-user")
	t.Setenv("XTREAM_PASSWORD", "private-pass")
	t.Setenv("XTREAM_STREAM_FORMAT", "ts")
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/private-user/private-pass/123" {
			w.Header().Set("Content-Type", "video/mp2t")
			_, _ = w.Write([]byte("mpeg-ts-data"))
			return
		}
		if r.URL.Path == "/player_api.php" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer provider.Close()
	t.Setenv("XTREAM_BASE_URL", provider.URL)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/xtream?action=stream&stream_id=123", nil)
	XtreamHandler(recorder, request)
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "video/mp2t" || recorder.Body.String() != "mpeg-ts-data" {
		t.Fatalf("unexpected TS proxy response: %d %q %q", recorder.Code, recorder.Header().Get("Content-Type"), recorder.Body.String())
	}
}

func TestXtreamHandlerServesNormalizedCategoriesChannelsAndEPG(t *testing.T) {
	t.Setenv("VERCEL", "")
	t.Setenv("GLANCE_PASSCODE", "")
	t.Setenv("XTREAM_USERNAME", "private-user")
	t.Setenv("XTREAM_PASSWORD", "private-pass")
	t.Setenv("XTREAM_STREAM_FORMAT", "m3u8")
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/live/private-user/private-pass/123.m3u8" {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:5,Live\nsegment.ts\n"))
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
	if channelRows[0].StreamID != "123" || channelRows[0].StreamURL != "/api/xtream?action=stream&stream_id=123" {
		t.Fatalf("unexpected normalized channel: %+v", channelRows[0])
	}
	if strings.Contains(channels.Body.String(), "private-pass") {
		t.Fatal("channel JSON must not expose provider credentials")
	}

	stream := call("action=stream&stream_id=123")
	if stream.Code != http.StatusOK || strings.Contains(stream.Body.String(), "private-user") || strings.Contains(stream.Body.String(), "private-pass") || !strings.Contains(stream.Body.String(), "/api/xtream?action=asset&token=") {
		t.Fatalf("unexpected proxied stream manifest: %d %s", stream.Code, stream.Body.String())
	}

	epg := call("action=epg&stream_id=123")
	var programs []XtreamProgram
	if epg.Code != http.StatusOK || json.Unmarshal(epg.Body.Bytes(), &programs) != nil || len(programs) != 1 {
		t.Fatalf("unexpected EPG response: %d %s", epg.Code, epg.Body.String())
	}
	if programs[0].Title != "News now" || programs[0].StartTimestamp != "1735725600" {
		t.Fatalf("unexpected normalized EPG program: %+v", programs[0])
	}
}
