package handler

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	m3uCacheTTL     = 30 * time.Minute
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
	rtpDASHAssetRe = regexp.MustCompile(`^segment_ct(?:video|audio)_cfm4s_rid[A-Za-z0-9]+_(?:cs[0-9]+|cinit)_mpd\.m4s$`)
)

type LiveStream struct {
	Name        string            `json:"name"`
	URL         string            `json:"url"`
	Logo        string            `json:"logo,omitempty"`
	Format      string            `json:"format,omitempty"`
	ExternalURL string            `json:"externalUrl,omitempty"`
	ClearKeys   map[string]string `json:"clearKeys,omitempty"`
	Qualities   map[string]string `json:"qualities,omitempty"`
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

// StreamsHandler returns supported HTTPS HLS and approved clear-DASH entries from the public M3U playlist.
func StreamsHandler(w http.ResponseWriter, r *http.Request) {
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

	streamsCacheMu.Lock()
	cached, hasCached := streamsCache[playlistURL]
	if hasCached && time.Since(cached.fetchedAt) < m3uCacheTTL {
		response := StreamsResponse{FetchedAt: cached.fetchedAt.UTC().Format(time.RFC3339), Sources: sourceStatuses, ActiveSource: activeSource, Streams: append([]LiveStream(nil), cached.streams...)}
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
			response := StreamsResponse{FetchedAt: cached.fetchedAt.UTC().Format(time.RFC3339), Sources: sourceStatuses, ActiveSource: activeSource, Streams: append([]LiveStream(nil), cached.streams...)}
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

	_ = json.NewEncoder(w).Encode(StreamsResponse{FetchedAt: fetchedAt.UTC().Format(time.RFC3339), Sources: sourceStatuses, ActiveSource: activeSource, Streams: streams})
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
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "#EXTINF:") {
			currentGroup = m3uAttribute(m3uGroupRe, line)
			currentLogo = m3uAttribute(m3uLogoRe, line)
			currentName = m3uAttribute(m3uNameRe, line)
			currentClearKeys = nil
			if comma := strings.IndexByte(line, ','); comma >= 0 {
				if title := strings.TrimSpace(line[comma+1:]); title != "" {
					currentName = title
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
			if parsedLogo, logoErr := url.Parse(currentLogo); logoErr == nil && parsedLogo.Scheme == "https" {
				logo = parsedLogo.String()
			}
			if strings.HasSuffix(strings.ToLower(streamURL.Path), ".m3u8") {
				streams = append(streams, LiveStream{Name: currentName, URL: streamURL.String(), Logo: logo})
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
			streams[i].Qualities = knownStreamQualityURLs(variant)
		}
	}
	return streams
}

// knownStreamQualityURLs returns the published IOL renditions for the preferred TVI feeds.
// Those renditions share the signed URL query string and differ only in the path quality label.
func knownStreamQualityURLs(rawURL string) map[string]string {
	parsed, err := url.Parse(rawURL)
	if err != nil || !strings.Contains(parsed.Path, "-720p/") {
		return nil
	}
	qualities := make(map[string]string, 4)
	for _, quality := range []string{"240p", "360p", "480p", "720p"} {
		candidate := *parsed
		candidate.Path = strings.Replace(parsed.Path, "-720p/", "-"+quality+"/", 1)
		qualities[quality] = candidate.String()
	}
	return qualities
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
