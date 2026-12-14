package handler

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"glance/auth"
	"glance/userdata"
)

const (
	m3uPlaylistURL  = "https://raw.githubusercontent.com/LITUATUI/M3UPT/refs/heads/main/M3U/M3UPT.m3u"
	m3uMaxBytes     = 2 << 20
	m3uCacheTTL     = 0 // HLS entries may contain very short-lived signed URLs.
	m3uCacheEntries = 64
)

var (
	streamsHTTPClient = &http.Client{Timeout: 15 * time.Second}
	m3uGroupRe        = regexp.MustCompile(`(?:^|\s)group-title="([^"]*)"`)
	m3uLogoRe         = regexp.MustCompile(`(?:^|\s)tvg-logo="([^"]*)"`)
	m3uNameRe         = regexp.MustCompile(`(?:^|\s)tvg-name="([^"]*)"`)
	streamsCacheMu    sync.Mutex
	streamsCache      = map[string]streamsCacheEntry{}
	rtpDASHChannels   = map[string]rtpDASHChannel{
		"rtp-1":        {name: "RTP 1", path: "liverepeater/rtpClean1HD.smil", officialURL: "https://www.rtp.pt/play/direto/rtp1", protected: true},
		"rtp-2":        {name: "RTP 2", path: "liverepeater/rtpClean2HD.smil", officialURL: "https://www.rtp.pt/play/direto/rtp2", protected: true},
		"rtp-noticias": {name: "RTP Notícias", path: "livetvhlsDVR/rtpnHDdvr.smil"},
		"rtp-memoria":  {name: "RTP Memória", path: "liverepeater/rtpmem.smil"},
		"rtp-acores":   {name: "RTP Açores", path: "liverepeater/rtpacoresHD.smil", officialURL: "https://www.rtp.pt/play/direto/rtpacores"},
		"rtp-madeira":  {name: "RTP Madeira", path: "liverepeater/rtpmadeira.smil"},
		"rtp-africa":   {name: "RTP África", path: "liverepeater/rtpafrica.smil"},
		"rtp-mundo":    {name: "RTP Mundo", path: "liverepeater/rtpi.smil"},
	}
	rtpDASHAssetRe    = regexp.MustCompile(`^segment_ct(?:video|audio)_cfm4s_rid[A-Za-z0-9]+_(?:cs[0-9]+|cinit)_mpd\.m4s$`)
	hlsURIAttributeRe = regexp.MustCompile(`URI="([^"]+)"`)
)

type LiveStream struct {
	Name           string                `json:"name"`
	URL            string                `json:"url"`
	Logo           string                `json:"logo,omitempty"`
	Format         string                `json:"format,omitempty"`
	ExternalURL    string                `json:"externalUrl,omitempty"`
	ClearKeys      map[string]string     `json:"clearKeys,omitempty"`
	Qualities      map[string]string     `json:"qualities,omitempty"`
	RequestHeaders *streamRequestHeaders `json:"-"`
}

type streamRequestHeaders struct {
	UserAgent string `json:"userAgent"`
	Origin    string `json:"origin"`
	Referer   string `json:"referer"`
}

type rtpDASHChannel struct {
	name        string
	path        string
	officialURL string
	protected   bool
}

type StreamsResponse struct {
	FetchedAt    string                  `json:"fetchedAt"`
	Sources      []userdata.SourceStatus `json:"sources,omitempty"`
	ActiveSource string                  `json:"activeSource,omitempty"`
	Streams      []LiveStream            `json:"streams"`
}

type streamsCacheEntry struct {
	streams   []LiveStream
	fetchedAt time.Time
}

type hlsProxyPayload struct {
	URL       string               `json:"u"`
	Headers   streamRequestHeaders `json:"h"`
	ExpiresAt int64                `json:"e"`
}

// StreamsHandler returns supported HTTPS HLS and approved clear-DASH entries from the public M3U playlist.
func StreamsHandler(w http.ResponseWriter, r *http.Request) {
	if token := hlsProxyToken(r); token != "" {
		hlsStreamProxyHandler(w, r, token)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !auth.RequireAuth(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	settings, hasUserSettings, err := settingsForRequest(r)
	if err != nil {
		auth.WriteJSONError(w, http.StatusServiceUnavailable, "Unable to load your dashboard settings")
		return
	}
	playlistURL := m3uPlaylistURL
	activeSource := "default-m3upt"
	var sourceStatuses []userdata.SourceStatus
	if hasUserSettings {
		available := make([]userdata.M3USource, 0, len(settings.M3USources))
		for _, source := range settings.M3USources {
			if source.URL != "" {
				sourceStatuses = append(sourceStatuses, userdata.SourceStatus{ID: source.ID, Name: source.Name, Enabled: source.Enabled, Configured: true})
			}
			if source.Enabled && source.URL != "" {
				available = append(available, source)
			}
		}
		if len(available) == 0 {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(StreamsResponse{Sources: sourceStatuses, Streams: []LiveStream{}})
			return
		}
		activeSource = strings.TrimSpace(r.URL.Query().Get("source_id"))
		if activeSource == "" {
			activeSource = available[0].ID
		}
		selected := false
		for _, source := range available {
			if source.ID == activeSource {
				playlistURL = source.URL
				selected = true
				break
			}
		}
		if !selected {
			auth.WriteJSONError(w, http.StatusBadRequest, "unknown or disabled M3U source")
			return
		}
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}

	forceRefresh := r.URL.Query().Get("refresh") == "1"
	streamsCacheMu.Lock()
	cached, hasCached := streamsCache[playlistURL]
	if !forceRefresh && hasCached && time.Since(cached.fetchedAt) < m3uCacheTTL {
		response := StreamsResponse{FetchedAt: cached.fetchedAt.UTC().Format(time.RFC3339), Sources: sourceStatuses, ActiveSource: activeSource, Streams: browserSafeStreams(cached.streams)}
		streamsCacheMu.Unlock()
		_ = json.NewEncoder(w).Encode(response)
		return
	}
	streamsCacheMu.Unlock()

	streams, err := fetchM3UStreams(playlistURL, hasUserSettings)
	if err != nil {
		streamsCacheMu.Lock()
		cached, hasCached = streamsCache[playlistURL]
		if hasCached && len(cached.streams) > 0 {
			response := StreamsResponse{FetchedAt: cached.fetchedAt.UTC().Format(time.RFC3339), Sources: sourceStatuses, ActiveSource: activeSource, Streams: browserSafeStreams(cached.streams)}
			streamsCacheMu.Unlock()
			_ = json.NewEncoder(w).Encode(response)
			return
		}
		streamsCacheMu.Unlock()
		auth.WriteJSONError(w, http.StatusBadGateway, "M3U playlist is temporarily unavailable")
		return
	}

	streamsCacheMu.Lock()
	fetchedAt := time.Now()
	for key, entry := range streamsCache {
		if fetchedAt.Sub(entry.fetchedAt) >= m3uCacheTTL {
			delete(streamsCache, key)
		}
	}
	if len(streamsCache) >= m3uCacheEntries {
		oldestKey := ""
		var oldest time.Time
		for key, entry := range streamsCache {
			if oldestKey == "" || entry.fetchedAt.Before(oldest) {
				oldestKey, oldest = key, entry.fetchedAt
			}
		}
		delete(streamsCache, oldestKey)
	}
	streamsCache[playlistURL] = streamsCacheEntry{streams: append([]LiveStream(nil), streams...), fetchedAt: fetchedAt}
	streamsCacheMu.Unlock()

	_ = json.NewEncoder(w).Encode(StreamsResponse{FetchedAt: fetchedAt.UTC().Format(time.RFC3339), Sources: sourceStatuses, ActiveSource: activeSource, Streams: browserSafeStreams(streams)})
}

func hlsProxyToken(r *http.Request) string {
	if token := strings.TrimSpace(r.URL.Query().Get("hls_proxy")); token != "" {
		return token
	}
	const prefix = "/api/streams/hls/"
	if strings.HasPrefix(r.URL.Path, prefix) {
		return strings.TrimPrefix(r.URL.Path, prefix)
	}
	return ""
}

func browserSafeStreams(streams []LiveStream) []LiveStream {
	result := append([]LiveStream(nil), streams...)
	for i := range result {
		stream := &result[i]
		if stream.RequestHeaders == nil || !validIOLRequestHeaders(*stream.RequestHeaders) || !validIOLHLSURL(stream.URL) {
			stream.RequestHeaders = nil
			continue
		}
		if proxyURL, err := makeHLSProxyURL(stream.URL, *stream.RequestHeaders); err == nil {
			stream.URL = proxyURL
			if len(stream.Qualities) > 0 {
				qualities := make(map[string]string, len(stream.Qualities))
				for name, rawURL := range stream.Qualities {
					if proxied, proxyErr := makeHLSProxyURL(rawURL, *stream.RequestHeaders); proxyErr == nil {
						qualities[name] = proxied
					}
				}
				stream.Qualities = qualities
			}
		}
		stream.RequestHeaders = nil
	}
	return result
}

func streamProxyEncryptionKey() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("CONFIG_ENCRYPTION_KEY"))
	if raw == "" {
		return nil, fmt.Errorf("stream proxy encryption is not configured")
	}
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	return nil, fmt.Errorf("stream proxy encryption is not configured")
}

func validIOLHLSURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	return (host == "iol.pt" || strings.HasSuffix(host, ".iol.pt")) && (parsed.Port() == "" || parsed.Port() == "443")
}

func validIOLRequestHeaders(headers streamRequestHeaders) bool {
	if len(headers.UserAgent) < 8 || len(headers.UserAgent) > 512 || strings.ContainsAny(headers.UserAgent, "\r\n") {
		return false
	}
	origin, originErr := url.Parse(headers.Origin)
	referer, refererErr := url.Parse(headers.Referer)
	return originErr == nil && refererErr == nil && origin.Scheme == "https" && strings.EqualFold(origin.Hostname(), "tviplayer.iol.pt") && origin.Path == "" && origin.RawQuery == "" && referer.Scheme == "https" && strings.EqualFold(referer.Hostname(), "tviplayer.iol.pt") && referer.User == nil
}

func makeHLSProxyURL(rawURL string, headers streamRequestHeaders) (string, error) {
	if !validIOLHLSURL(rawURL) || !validIOLRequestHeaders(headers) {
		return "", fmt.Errorf("unsupported HLS proxy target")
	}
	key, err := streamProxyEncryptionKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(hlsProxyPayload{URL: rawURL, Headers: headers, ExpiresAt: time.Now().Add(6 * time.Hour).Unix()})
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, payload, []byte("glance-hls-proxy-v1"))
	token := base64.RawURLEncoding.EncodeToString(sealed)
	return "/api/streams/hls/" + token, nil
}

func decodeHLSProxyToken(token string) (hlsProxyPayload, error) {
	var payload hlsProxyPayload
	if len(token) < 32 || len(token) > 8192 {
		return payload, fmt.Errorf("invalid stream token")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return payload, fmt.Errorf("invalid stream token")
	}
	key, err := streamProxyEncryptionKey()
	if err != nil {
		return payload, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return payload, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(sealed) < gcm.NonceSize() {
		return payload, fmt.Errorf("invalid stream token")
	}
	nonce, ciphertext := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte("glance-hls-proxy-v1"))
	if err != nil || json.Unmarshal(plaintext, &payload) != nil || payload.ExpiresAt < time.Now().Unix() || !validIOLHLSURL(payload.URL) || !validIOLRequestHeaders(payload.Headers) {
		return hlsProxyPayload{}, fmt.Errorf("invalid stream token")
	}
	return payload, nil
}

func hlsProxyHTTPClient() *http.Client {
	client := publicSourceHTTPClient(25 * time.Second)
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || !validIOLHLSURL(req.URL.String()) {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return client
}

func hlsStreamProxyHandler(w http.ResponseWriter, r *http.Request, token string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !auth.RequireAuth(w, r) {
		return
	}
	payload, err := decodeHLSProxyToken(token)
	if err != nil {
		auth.WriteJSONError(w, http.StatusNotFound, "HLS stream asset not found")
		return
	}
	request, err := http.NewRequestWithContext(r.Context(), r.Method, payload.URL, nil)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, "HLS source is temporarily unavailable")
		return
	}
	request.Header.Set("User-Agent", payload.Headers.UserAgent)
	request.Header.Set("Origin", payload.Headers.Origin)
	request.Header.Set("Referer", payload.Headers.Referer)
	request.Header.Set("Accept", "*/*")
	if rangeHeader := r.Header.Get("Range"); rtpRangeRe.MatchString(rangeHeader) {
		request.Header.Set("Range", rangeHeader)
	}
	response, err := hlsProxyHTTPClient().Do(request)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, "HLS source is temporarily unavailable")
		return
	}
	defer response.Body.Close()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	for _, header := range []string{"Content-Range", "Accept-Ranges", "Last-Modified"} {
		if value := response.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		if response.StatusCode == http.StatusForbidden {
			auth.WriteJSONError(w, http.StatusForbidden, "HLS provider rejected this stream request")
		} else {
			auth.WriteJSONError(w, http.StatusBadGateway, "HLS source is temporarily unavailable")
		}
		return
	}

	parsed, _ := url.Parse(payload.URL)
	isManifest := parsed != nil && strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8")
	if contentType := response.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
		isManifest = isManifest || strings.Contains(strings.ToLower(contentType), "mpegurl")
	}
	if isManifest && r.Method == http.MethodGet {
		body, readErr := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
		if readErr != nil || len(body) > 1<<20 {
			auth.WriteJSONError(w, http.StatusBadGateway, "HLS manifest could not be read")
			return
		}
		rewritten, rewriteErr := rewriteHLSManifest(body, parsed, payload.Headers)
		if rewriteErr != nil {
			auth.WriteJSONError(w, http.StatusBadGateway, "HLS manifest format is not supported")
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprint(len(rewritten)))
		w.WriteHeader(response.StatusCode)
		_, _ = w.Write(rewritten)
		return
	}
	if response.ContentLength >= 0 {
		w.Header().Set("Content-Length", fmt.Sprint(response.ContentLength))
	}
	w.WriteHeader(response.StatusCode)
	if r.Method == http.MethodGet {
		_, _ = io.Copy(w, response.Body)
	}
}

func rewriteHLSManifest(body []byte, base *url.URL, headers streamRequestHeaders) ([]byte, error) {
	lines := strings.Split(string(body), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			var rewriteErr error
			lines[i] = hlsURIAttributeRe.ReplaceAllStringFunc(line, func(attribute string) string {
				match := hlsURIAttributeRe.FindStringSubmatch(attribute)
				if len(match) != 2 {
					return attribute
				}
				proxied, err := proxyHLSReference(base, match[1], headers)
				if err != nil {
					rewriteErr = err
					return attribute
				}
				if proxied == "" {
					return attribute
				}
				return `URI="` + proxied + `"`
			})
			if rewriteErr != nil {
				return nil, rewriteErr
			}
			continue
		}
		proxied, err := proxyHLSReference(base, trimmed, headers)
		if err != nil {
			return nil, err
		}
		if proxied != "" {
			lines[i] = strings.Replace(line, trimmed, proxied, 1)
		}
	}
	return []byte(strings.Join(lines, "\n")), nil
}

func proxyHLSReference(base *url.URL, reference string, headers streamRequestHeaders) (string, error) {
	resolved, err := base.Parse(reference)
	if err != nil {
		return "", err
	}
	if resolved.RawQuery == "" && base.RawQuery != "" {
		if parsedReference, parseErr := url.Parse(reference); parseErr == nil && parsedReference.RawQuery == "" {
			resolved.RawQuery = base.RawQuery
		}
	}
	if !validIOLHLSURL(resolved.String()) {
		return "", nil
	}
	return makeHLSProxyURL(resolved.String(), headers)
}

func fetchM3UStreams(playlistURL string, userSource bool) ([]LiveStream, error) {
	if !isHTTPURL(playlistURL) {
		return nil, fmt.Errorf("invalid playlist URL")
	}
	client := streamsHTTPClient
	if userSource {
		client = publicSourceHTTPClient(15 * time.Second)
	}
	req, err := http.NewRequest(http.MethodGet, playlistURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GlanceDashboard/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("playlist source returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, m3uMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > m3uMaxBytes {
		return nil, fmt.Errorf("playlist exceeds %d bytes", m3uMaxBytes)
	}
	streams := parseM3UStreams(string(body))
	if len(streams) == 0 {
		return nil, fmt.Errorf("playlist contains no compatible HTTPS TV streams")
	}
	return resolvePreferredM3UVariantsWithClient(streams, client), nil
}

func parseM3UStreams(playlist string) []LiveStream {
	streams := make([]LiveStream, 0, 100)
	scanner := bufio.NewScanner(strings.NewReader(playlist))
	scanner.Buffer(make([]byte, 4096), 64*1024)
	var currentName string
	var currentGroup string
	var currentLogo string
	var currentClearKeys map[string]string
	var currentRequestHeaders streamRequestHeaders
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "#EXTINF:") {
			currentGroup = m3uAttribute(m3uGroupRe, line)
			currentLogo = m3uAttribute(m3uLogoRe, line)
			currentName = m3uAttribute(m3uNameRe, line)
			currentClearKeys = nil
			currentRequestHeaders = streamRequestHeaders{}
			if comma := strings.IndexByte(line, ','); comma >= 0 {
				if title := strings.TrimSpace(line[comma+1:]); title != "" {
					currentName = title
				}
			}
			continue
		}
		if strings.HasPrefix(line, "#EXTVLCOPT:") {
			key, value, ok := strings.Cut(strings.TrimPrefix(line, "#EXTVLCOPT:"), "=")
			if ok {
				switch strings.ToLower(strings.TrimSpace(key)) {
				case "http-user-agent":
					currentRequestHeaders.UserAgent = strings.TrimSpace(value)
				case "http-origin":
					currentRequestHeaders.Origin = strings.TrimSpace(value)
				case "http-referrer":
					currentRequestHeaders.Referer = strings.TrimSpace(value)
				}
			}
			continue
		}
		if strings.HasPrefix(line, "#KODIPROP:inputstream.adaptive.drm_legacy=org.w3.clearkey|") {
			if keyID, key, ok := parseLegacyClearKey(line); ok {
				currentClearKeys = map[string]string{keyID: key}
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || currentName == "" {
			continue
		}
		streamURL, err := url.Parse(line)
		if err == nil && strings.EqualFold(streamURL.Scheme, "https") && streamURL.Hostname() != "" && strings.EqualFold(currentGroup, "TV") {
			logo := ""
			var requestHeaders *streamRequestHeaders
			if currentRequestHeaders.UserAgent != "" || currentRequestHeaders.Origin != "" || currentRequestHeaders.Referer != "" {
				headerCopy := currentRequestHeaders
				requestHeaders = &headerCopy
			}
			if parsedLogo, logoErr := url.Parse(currentLogo); logoErr == nil && parsedLogo.Scheme == "https" {
				logo = parsedLogo.String()
			}
			if strings.HasSuffix(strings.ToLower(streamURL.Path), ".m3u8") {
				streams = append(streams, LiveStream{Name: currentName, URL: streamURL.String(), Logo: logo, RequestHeaders: requestHeaders})
			} else if slug, channel, ok := rtpDASHStreamForM3U(currentName, streamURL); ok {
				stream := LiveStream{Name: currentName, Logo: logo}
				if channel.protected {
					stream.URL = "/api/streams/rtp/" + slug + "/manifest.mpd"
					stream.Format = "drm"
					stream.ExternalURL = channel.officialURL
					stream.ClearKeys = currentClearKeys
				} else {
					stream.URL = "/api/streams/rtp/" + slug + "/manifest.mpd"
					stream.Format = "dash"
				}
				streams = append(streams, stream)
			}
		}
		currentName = ""
		currentGroup = ""
		currentLogo = ""
		currentClearKeys = nil
		currentRequestHeaders = streamRequestHeaders{}
	}
	preferred := map[string]int{
		"TVI":               0,
		"CNN Portugal":      1,
		"TVI Internacional": 2,
		"V+ TVI":            3,
		"RTP 1":             4,
		"RTP 2":             5,
		"RTP Notícias":      6,
		"RTP Memória":       7,
		"RTP Açores":        8,
		"RTP Madeira":       9,
		"RTP África":        10,
		"RTP Mundo":         11,
	}
	sort.SliceStable(streams, func(i, j int) bool {
		iRank, iPreferred := preferred[streams[i].Name]
		jRank, jPreferred := preferred[streams[j].Name]
		if iPreferred != jPreferred {
			return iPreferred
		}
		if iPreferred {
			return iRank < jRank
		}
		return false
	})
	return streams
}

func parseLegacyClearKey(line string) (string, string, bool) {
	const prefix = "#KODIPROP:inputstream.adaptive.drm_legacy=org.w3.clearkey|"
	if !strings.HasPrefix(line, prefix) {
		return "", "", false
	}
	parts := strings.SplitN(strings.TrimPrefix(line, prefix), ":", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	keyID, err := hex.DecodeString(strings.TrimSpace(parts[0]))
	if err != nil || len(keyID) != 16 {
		return "", "", false
	}
	key, err := hex.DecodeString(strings.TrimSpace(parts[1]))
	if err != nil || len(key) != 16 {
		return "", "", false
	}
	return base64.RawURLEncoding.EncodeToString(keyID), base64.RawURLEncoding.EncodeToString(key), true
}

func rtpDASHStreamForM3U(name string, streamURL *url.URL) (string, rtpDASHChannel, bool) {
	if streamURL == nil || !strings.EqualFold(streamURL.Hostname(), "streaming-live.rtp.pt") || !strings.EqualFold(streamURL.Path[strings.LastIndex(streamURL.Path, "/")+1:], "manifest.mpd") {
		return "", rtpDASHChannel{}, false
	}
	for slug, channel := range rtpDASHChannels {
		if channel.name == name && streamURL.Path == "/"+channel.path+"/manifest.mpd" {
			return slug, channel, true
		}
	}
	return "", rtpDASHChannel{}, false
}

func resolvePreferredM3UVariants(streams []LiveStream) []LiveStream {
	return resolvePreferredM3UVariantsWithClient(streams, streamsHTTPClient)
}

func resolvePreferredM3UVariantsWithClient(streams []LiveStream, client *http.Client) []LiveStream {
	preferred := map[string]bool{
		"TVI":               true,
		"CNN Portugal":      true,
		"TVI Internacional": true,
		"V+ TVI":            true,
	}
	for i := range streams {
		if !preferred[streams[i].Name] {
			continue
		}
		parsed, err := url.Parse(streams[i].URL)
		if err != nil || !strings.EqualFold(parsed.Hostname(), "raw.githubusercontent.com") {
			continue
		}
		req, err := http.NewRequest(http.MethodGet, streams[i].URL, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "GlanceDashboard/1.0")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		if variant := firstM3UVariant(streams[i].URL, string(body)); variant != "" {
			streams[i].URL = variant
			streams[i].Qualities = nil
		}
	}
	return streams
}

func firstM3UVariant(baseURL string, body string) string {
	scanner := bufio.NewScanner(strings.NewReader(body))
	waitingForVariant := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "#EXT-X-STREAM-INF:") {
			waitingForVariant = true
			continue
		}
		if waitingForVariant && line != "" && !strings.HasPrefix(line, "#") {
			base, err := url.Parse(baseURL)
			if err != nil {
				return ""
			}
			variant, err := base.Parse(line)
			if err != nil || !strings.EqualFold(variant.Scheme, "https") || variant.Hostname() == "" {
				return ""
			}
			return variant.String()
		}
	}
	return ""
}

func m3uAttribute(re *regexp.Regexp, line string) string {
	match := re.FindStringSubmatch(line)
	if len(match) > 1 {
		return strings.TrimSpace(match[1])
	}
	return ""
}
