package handler

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"glance/auth"
	"glance/userdata"
)

const (
	xtreamMaxAPIBytes      = 8 << 20
	xtreamMaxPlaylistBytes = 2 << 20
	xtreamAssetLifetime    = time.Hour
)

var (
	xtreamIDRe        = regexp.MustCompile(`^[0-9]+$`)
	xtreamURIAttrRe   = regexp.MustCompile(`URI=(?:"([^"]+)"|([^,\s]+))`)
	xtreamAPIClient   = &http.Client{Timeout: 15 * time.Second}
	xtreamMediaClient = &http.Client{Transport: func() *http.Transport {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.ResponseHeaderTimeout = 20 * time.Second
		return transport
	}()}
	xtreamStreamBaseMu    sync.Mutex
	xtreamStreamBaseCache = map[string]xtreamStreamBaseEntry{}
)

type xtreamStreamBaseEntry struct {
	base      *url.URL
	expiresAt time.Time
}

type xtreamConfig struct {
	base          *url.URL
	streamBase    *url.URL
	username      string
	password      string
	streamFormat  string
	redirectHosts []string
	sourceID      string
	userSource    bool
}

type XtreamCategory struct {
	CategoryID   string `json:"categoryId"`
	CategoryName string `json:"categoryName"`
}

type XtreamChannel struct {
	StreamID     string `json:"streamId"`
	Name         string `json:"name"`
	Icon         string `json:"icon,omitempty"`
	EPGChannel   string `json:"epgChannelId,omitempty"`
	CategoryID   string `json:"categoryId,omitempty"`
	Number       string `json:"number,omitempty"`
	StreamURL    string `json:"streamUrl"`
	StreamFormat string `json:"streamFormat"`
}

type XtreamProgram struct {
	Title          string `json:"title"`
	Description    string `json:"description,omitempty"`
	Start          string `json:"start,omitempty"`
	End            string `json:"end,omitempty"`
	StartTimestamp string `json:"startTimestamp,omitempty"`
	StopTimestamp  string `json:"stopTimestamp,omitempty"`
}

type xtreamAssetPayload struct {
	URL       string `json:"url"`
	ExpiresAt int64  `json:"expiresAt"`
}

// XtreamHandler serves the authenticated Xtream Codes API and an opaque-token
// HLS asset proxy plus a proxied live stream. Account credentials are read only from server environment
// and are never included in the JSON returned to the browser.
func XtreamHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !auth.RequireAuth(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")

	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}

	settings, hasUserSettings, settingsErr := settingsForRequest(r)
	if settingsErr != nil {
		auth.WriteJSONError(w, http.StatusServiceUnavailable, "Unable to load your dashboard settings")
		return
	}
	cfg, configured := loadXtreamConfig()
	var userSources []userdata.XtreamSourceStatus
	if hasUserSettings {
		cfg, configured = xtreamConfig{}, false
		userSources = make([]userdata.XtreamSourceStatus, 0, len(settings.Xtream))
		selectedID := strings.TrimSpace(r.URL.Query().Get("source_id"))
		for _, source := range settings.Xtream {
			isConfigured := source.BaseURL != "" && source.Username != "" && source.Password != ""
			userSources = append(userSources, userdata.XtreamSourceStatus{ID: source.ID, Name: source.Name, Enabled: source.Enabled, Configured: isConfigured})
			if !configured && source.Enabled && isConfigured && (selectedID == "" || selectedID == source.ID) {
				cfg, configured = loadXtreamSourceConfig(source)
			}
		}
		if selectedID != "" && (!configured || cfg.sourceID != selectedID) {
			if strings.EqualFold(r.URL.Query().Get("action"), "status") {
				configured = false
			} else {
				auth.WriteJSONError(w, http.StatusBadRequest, "unknown, disabled, or invalid Xtream source")
				return
			}
		}
	}
	action := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("action")))
	if action == "status" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"configured": configured, "streamFormat": cfg.streamFormat, "sources": userSources, "activeSource": cfg.sourceID})
		return
	}
	if !configured {
		auth.WriteJSONError(w, http.StatusServiceUnavailable, "Xtream is not configured on the server")
		return
	}

	switch action {
	case "categories":
		xtreamServeCategories(w, r, cfg)
	case "channels":
		xtreamServeChannels(w, r, cfg)
	case "epg":
		xtreamServeEPG(w, r, cfg)
	case "stream":
		id := strings.TrimSpace(r.URL.Query().Get("stream_id"))
		if !xtreamIDRe.MatchString(id) {
			auth.WriteJSONError(w, http.StatusBadRequest, "invalid stream id")
			return
		}
		streamBase := xtreamResolveStreamBase(cfg)
		xtreamProxyMedia(w, r, cfg, xtreamStreamURLAtBase(cfg, streamBase, id), streamBase.Host)
	case "asset":
		assetURL, err := xtreamOpenAsset(cfg, r.URL.Query().Get("token"))
		if err != nil {
			auth.WriteJSONError(w, http.StatusNotFound, "stream asset expired or unavailable")
			return
		}
		xtreamProxyMedia(w, r, cfg, assetURL, assetURL.Host)
	default:
		auth.WriteJSONError(w, http.StatusBadRequest, "unknown Xtream action")
	}
}

func loadXtreamConfig() (xtreamConfig, bool) {
	baseText := strings.TrimSpace(os.Getenv("XTREAM_BASE_URL"))
	username := strings.TrimSpace(os.Getenv("XTREAM_USERNAME"))
	password := strings.TrimSpace(os.Getenv("XTREAM_PASSWORD"))
	if baseText == "" || username == "" || password == "" {
		return xtreamConfig{}, false
	}
	streamFormat := strings.ToLower(strings.TrimSpace(os.Getenv("XTREAM_STREAM_FORMAT")))
	if streamFormat == "" {
		streamFormat = "m3u8"
	}
	if streamFormat != "ts" && streamFormat != "m3u8" {
		return xtreamConfig{}, false
	}
	redirectHosts := xtreamParseRedirectHosts(os.Getenv("XTREAM_REDIRECT_HOSTS"))
	base, validBase := parseXtreamBaseURL(baseText)
	if !validBase {
		return xtreamConfig{}, false
	}
	var streamBase *url.URL
	if streamBaseText := strings.TrimSpace(os.Getenv("XTREAM_STREAM_BASE_URL")); streamBaseText != "" {
		var validStreamBase bool
		streamBase, validStreamBase = parseXtreamBaseURL(streamBaseText)
		if !validStreamBase {
			return xtreamConfig{}, false
		}
	}
	return xtreamConfig{base: base, streamBase: streamBase, username: username, password: password, streamFormat: streamFormat, redirectHosts: redirectHosts}, true
}

func loadXtreamSourceConfig(source userdata.XtreamSource) (xtreamConfig, bool) {
	base, ok := parseXtreamBaseURL(strings.TrimSpace(source.BaseURL))
	if !ok || !xtreamRedirectHostIsPublic(base.Hostname()) || strings.TrimSpace(source.Username) == "" || strings.TrimSpace(source.Password) == "" {
		return xtreamConfig{}, false
	}
	return xtreamConfig{base: base, username: source.Username, password: source.Password, streamFormat: "m3u8", sourceID: source.ID, userSource: true}, true
}

func parseXtreamBaseURL(raw string) (*url.URL, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, false
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return parsed, true
}

func xtreamAPIURL(cfg xtreamConfig, query url.Values) *url.URL {
	endpoint := *cfg.base
	endpoint.Path = path.Join(cfg.base.Path, "player_api.php")
	if !strings.HasPrefix(endpoint.Path, "/") {
		endpoint.Path = "/" + endpoint.Path
	}
	query.Set("username", cfg.username)
	query.Set("password", cfg.password)
	endpoint.RawQuery = query.Encode()
	return &endpoint
}

func xtreamRequestJSON(cfg xtreamConfig, query url.Values) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, xtreamAPIURL(cfg, query).String(), nil)
	if err != nil {
		return nil, fmt.Errorf("prepare Xtream API request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GlanceDashboard/1.0")
	apiClient := xtreamAPIClient
	if cfg.userSource {
		apiClient = publicSourceHTTPClient(15 * time.Second)
	}
	resp, err := xtreamClientForHost(apiClient, cfg.base.Host).Do(req)
	if err != nil {
		return nil, fmt.Errorf("Xtream provider unavailable")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, xtreamMaxAPIBytes+1))
	if err != nil || len(body) > xtreamMaxAPIBytes {
		return nil, fmt.Errorf("Xtream response could not be read")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Xtream provider returned HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func xtreamServeCategories(w http.ResponseWriter, r *http.Request, cfg xtreamConfig) {
	query := url.Values{"action": {"get_live_categories"}}
	body, err := xtreamRequestJSON(cfg, query)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	rows, err := xtreamDecodeRows(body)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, "invalid category response from Xtream provider")
		return
	}
	categories := make([]XtreamCategory, 0, len(rows))
	for _, row := range rows {
		id := xtreamField(row, "category_id", "categoryId")
		name := xtreamField(row, "category_name", "categoryName")
		if id == "" || name == "" {
			continue
		}
		categories = append(categories, XtreamCategory{CategoryID: id, CategoryName: name})
	}
	xtreamWriteJSON(w, categories)
}

func xtreamServeChannels(w http.ResponseWriter, r *http.Request, cfg xtreamConfig) {
	query := url.Values{"action": {"get_live_streams"}}
	if categoryID := strings.TrimSpace(r.URL.Query().Get("category_id")); categoryID != "" && categoryID != "all" {
		if !xtreamIDRe.MatchString(categoryID) {
			auth.WriteJSONError(w, http.StatusBadRequest, "invalid category id")
			return
		}
		query.Set("category_id", categoryID)
	}
	body, err := xtreamRequestJSON(cfg, query)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	rows, err := xtreamDecodeRows(body)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, "invalid channel response from Xtream provider")
		return
	}
	channels := make([]XtreamChannel, 0, len(rows))
	for _, row := range rows {
		id := xtreamField(row, "stream_id", "streamId")
		if !xtreamIDRe.MatchString(id) {
			continue
		}
		name := xtreamField(row, "name")
		if name == "" {
			name = "Channel " + id
		}
		streamURL := "/api/xtream?action=stream&stream_id=" + url.QueryEscape(id)
		if cfg.sourceID != "" {
			streamURL += "&source_id=" + url.QueryEscape(cfg.sourceID)
		}
		channels = append(channels, XtreamChannel{
			StreamID:     id,
			Name:         name,
			Icon:         xtreamSafeIcon(xtreamField(row, "stream_icon", "cover"), cfg),
			EPGChannel:   xtreamField(row, "epg_channel_id", "epgChannelId"),
			CategoryID:   xtreamField(row, "category_id", "categoryId"),
			Number:       xtreamField(row, "num", "number"),
			StreamURL:    streamURL,
			StreamFormat: cfg.streamFormat,
		})
	}
	xtreamWriteJSON(w, channels)
}

func xtreamServeEPG(w http.ResponseWriter, r *http.Request, cfg xtreamConfig) {
	streamID := strings.TrimSpace(r.URL.Query().Get("stream_id"))
	if !xtreamIDRe.MatchString(streamID) {
		auth.WriteJSONError(w, http.StatusBadRequest, "invalid stream id")
		return
	}
	limit := 6
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil {
			if parsed < 1 {
				parsed = 1
			}
			if parsed > 20 {
				parsed = 20
			}
			limit = parsed
		}
	}
	query := url.Values{"action": {"get_short_epg"}, "stream_id": {streamID}, "limit": {strconv.Itoa(limit)}}
	body, err := xtreamRequestJSON(cfg, query)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	var raw struct {
		Listings []map[string]interface{} `json:"epg_listings"`
	}
	if json.Unmarshal(body, &raw) != nil || raw.Listings == nil {
		var rows []map[string]interface{}
		if json.Unmarshal(body, &rows) != nil {
			auth.WriteJSONError(w, http.StatusBadGateway, "invalid EPG response from Xtream provider")
			return
		}
		raw.Listings = rows
	}
	programs := make([]XtreamProgram, 0, len(raw.Listings))
	for _, row := range raw.Listings {
		programs = append(programs, XtreamProgram{
			Title:          xtreamDecodeText(xtreamField(row, "title")),
			Description:    xtreamDecodeText(xtreamField(row, "description")),
			Start:          xtreamField(row, "start", "start_time"),
			End:            xtreamField(row, "end", "stop", "end_time"),
			StartTimestamp: xtreamField(row, "start_timestamp", "startTimestamp"),
			StopTimestamp:  xtreamField(row, "stop_timestamp", "stopTimestamp", "end_timestamp"),
		})
	}
	xtreamWriteJSON(w, programs)
}

func xtreamDecodeRows(body []byte) ([]map[string]interface{}, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var rows []map[string]interface{}
	if err := decoder.Decode(&rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func xtreamSafeIcon(raw string, cfg xtreamConfig) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, secret := range []string{cfg.username, cfg.password} {
		if secret != "" && (strings.Contains(raw, secret) || strings.Contains(raw, url.QueryEscape(secret)) || strings.Contains(raw, url.PathEscape(secret))) {
			return ""
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	query := parsed.Query()
	query.Del("username")
	query.Del("password")
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func xtreamField(row map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if value, ok := row[key]; ok && value != nil {
			switch typed := value.(type) {
			case string:
				return strings.TrimSpace(typed)
			case json.Number:
				return typed.String()
			case float64:
				return strconv.FormatInt(int64(typed), 10)
			}
		}
	}
	return ""
}

func xtreamDecodeText(value string) string {
	value = strings.TrimSpace(value)
	encodings := []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding}
	for _, encoding := range encodings {
		if decoded, err := encoding.DecodeString(value); err == nil && utf8.Valid(decoded) {
			plain := strings.TrimSpace(string(decoded))
			if plain != "" {
				return plain
			}
		}
	}
	return value
}

func xtreamResolveStreamBase(cfg xtreamConfig) *url.URL {
	if cfg.streamBase != nil {
		resolved := *cfg.streamBase
		return &resolved
	}
	cacheKey := fmt.Sprintf("%x", xtreamAssetKey(cfg))
	now := time.Now()
	xtreamStreamBaseMu.Lock()
	if cached, ok := xtreamStreamBaseCache[cacheKey]; ok && now.Before(cached.expiresAt) {
		resolved := *cached.base
		xtreamStreamBaseMu.Unlock()
		return &resolved
	}
	xtreamStreamBaseMu.Unlock()

	resolved := *cfg.base
	if body, err := xtreamRequestJSON(cfg, url.Values{}); err == nil {
		resolved = *xtreamDeriveStreamBase(cfg, body)
	}
	xtreamStreamBaseMu.Lock()
	for key, cached := range xtreamStreamBaseCache {
		if !now.Before(cached.expiresAt) {
			delete(xtreamStreamBaseCache, key)
		}
	}
	cachedBase := resolved
	xtreamStreamBaseCache[cacheKey] = xtreamStreamBaseEntry{base: &cachedBase, expiresAt: now.Add(5 * time.Minute)}
	xtreamStreamBaseMu.Unlock()
	return &resolved
}

func xtreamDeriveStreamBase(cfg xtreamConfig, body []byte) *url.URL {
	fallback := *cfg.base
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var response map[string]map[string]interface{}
	if decoder.Decode(&response) != nil || response["server_info"] == nil {
		return &fallback
	}
	serverInfo := response["server_info"]
	serverURL := strings.TrimSpace(xtreamField(serverInfo, "url"))
	protocol := strings.ToLower(strings.TrimSpace(xtreamField(serverInfo, "server_protocol", "protocol")))
	if protocol != "http" && protocol != "https" {
		protocol = cfg.base.Scheme
	}
	candidate := *cfg.base
	if serverURL != "" {
		raw := serverURL
		if !strings.Contains(raw, "://") {
			raw = "//" + strings.TrimLeft(raw, "/")
		}
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Hostname() == "" || !strings.EqualFold(parsed.Hostname(), cfg.base.Hostname()) || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return &fallback
		}
		candidate.Host = parsed.Host
		if parsed.Path != "" {
			candidate.Path = strings.TrimRight(parsed.Path, "/")
		}
		if parsed.Scheme == "http" || parsed.Scheme == "https" {
			protocol = parsed.Scheme
		}
	}
	portKey := "port"
	if protocol == "https" {
		portKey = "https_port"
	}
	if rawPort := strings.TrimSpace(xtreamField(serverInfo, portKey)); rawPort != "" {
		port, err := strconv.Atoi(rawPort)
		if err != nil || port < 1 || port > 65535 {
			return &fallback
		}
		candidate.Host = net.JoinHostPort(candidate.Hostname(), strconv.Itoa(port))
	}
	candidate.Scheme = protocol
	candidate.RawPath = ""
	candidate.RawQuery = ""
	candidate.Fragment = ""
	return &candidate
}

func xtreamStreamURL(cfg xtreamConfig, streamID string) *url.URL {
	return xtreamStreamURLAtBase(cfg, cfg.base, streamID)
}

func xtreamStreamURLAtBase(cfg xtreamConfig, streamBase *url.URL, streamID string) *url.URL {
	if streamBase == nil {
		streamBase = cfg.base
	}
	streamPrefix := "/live/"
	streamPath := streamID + ".m3u8"
	if cfg.streamFormat == "ts" {
		// Xtream providers commonly expose MPEG-TS at /<user>/<pass>/<id>,
		// while HLS uses /live/<user>/<pass>/<id>.m3u8.
		streamPrefix = "/"
		streamPath = streamID
	}
	rawPath := strings.TrimRight(streamBase.EscapedPath(), "/") +
		streamPrefix + url.PathEscape(cfg.username) + "/" + url.PathEscape(cfg.password) + "/" + streamPath
	decodedPath, err := url.PathUnescape(rawPath)
	if err != nil {
		decodedPath = rawPath
	}
	streamURL := *streamBase
	streamURL.Path = decodedPath
	streamURL.RawPath = rawPath
	streamURL.RawQuery = ""
	return &streamURL
}

func xtreamProxyMedia(w http.ResponseWriter, r *http.Request, cfg xtreamConfig, target *url.URL, allowedHost string) {
	if !xtreamAllowedResource(allowedHost, target) {
		auth.WriteJSONError(w, http.StatusBadGateway, "Xtream media URL is not allowed")
		return
	}
	request, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), nil)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, "unable to prepare Xtream media request")
		return
	}
	request.Header.Set("User-Agent", "GlanceDashboard/1.0")
	request.Header.Set("Accept", r.Header.Get("Accept"))
	if rangeHeader := r.Header.Get("Range"); rangeHeader != "" {
		request.Header.Set("Range", rangeHeader)
	}
	mediaClient := xtreamMediaClient
	if cfg.userSource {
		mediaClient = publicSourceHTTPClient(30 * time.Second)
	}
	response, err := xtreamMediaClientForHosts(mediaClient, xtreamMediaAllowedHosts(cfg, allowedHost)).Do(request)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, "Xtream media source is temporarily unavailable")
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
	contentType := response.Header.Get("Content-Type")
	if contentType == "" && cfg.streamFormat == "ts" && response.StatusCode >= 200 && response.StatusCode < 300 {
		contentType = "video/mp2t"
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		w.WriteHeader(response.StatusCode)
		return
	}

	if r.Method == http.MethodGet && (strings.Contains(strings.ToLower(contentType), "mpegurl") || strings.HasSuffix(strings.ToLower(target.Path), ".m3u8")) {
		body, readErr := io.ReadAll(io.LimitReader(response.Body, xtreamMaxPlaylistBytes+1))
		if readErr != nil || len(body) > xtreamMaxPlaylistBytes {
			auth.WriteJSONError(w, http.StatusBadGateway, "Xtream playlist is too large")
			return
		}
		if !bytes.HasPrefix(bytes.TrimSpace(body), []byte("#EXTM3U")) {
			auth.WriteJSONError(w, http.StatusBadGateway, "Xtream returned an invalid HLS playlist")
			return
		}
		rewritten, rewriteErr := xtreamRewritePlaylist(cfg, response.Request.URL, body)
		if rewriteErr != nil {
			auth.WriteJSONError(w, http.StatusBadGateway, "Xtream playlist contains an unsupported media URL")
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(rewritten)))
		w.WriteHeader(response.StatusCode)
		_, _ = w.Write(rewritten)
		return
	}

	if response.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(response.ContentLength, 10))
	}
	w.WriteHeader(response.StatusCode)
	if r.Method == http.MethodGet {
		_, _ = io.Copy(w, response.Body)
	}
}

func xtreamRewritePlaylist(cfg xtreamConfig, playlistURL *url.URL, body []byte) ([]byte, error) {
	lines := strings.Split(string(body), "\n")
	for i, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			lines[i] = xtreamURIAttrRe.ReplaceAllStringFunc(rawLine, func(match string) string {
				parts := xtreamURIAttrRe.FindStringSubmatch(match)
				if len(parts) != 3 {
					return match
				}
				reference := parts[1]
				if reference == "" {
					reference = parts[2]
				}
				proxyURL, err := xtreamAssetProxyURL(cfg, playlistURL, reference)
				if err != nil {
					return "URI=\"\""
				}
				return "URI=\"" + proxyURL + "\""
			})
			if strings.Contains(lines[i], `URI=""`) || (strings.Contains(rawLine, "URI=") && !strings.Contains(lines[i], "/api/xtream?")) {
				return nil, fmt.Errorf("invalid HLS URI attribute")
			}
			continue
		}
		proxyURL, err := xtreamAssetProxyURL(cfg, playlistURL, line)
		if err != nil {
			return nil, err
		}
		lines[i] = proxyURL
	}
	return []byte(strings.Join(lines, "\n")), nil
}

func xtreamAssetProxyURL(cfg xtreamConfig, playlistURL *url.URL, reference string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(reference))
	if err != nil {
		return "", err
	}
	target := playlistURL.ResolveReference(parsed)
	if !xtreamAllowedResource(playlistURL.Host, target) || !strings.EqualFold(playlistURL.Scheme, target.Scheme) {
		return "", fmt.Errorf("resource is outside the Xtream media origin")
	}
	token, err := xtreamSealAsset(cfg, target)
	if err != nil {
		return "", err
	}
	query := url.Values{"action": {"asset"}, "token": {token}}
	if cfg.sourceID != "" {
		query.Set("source_id", cfg.sourceID)
	}
	return "/api/xtream?" + query.Encode(), nil
}

func xtreamAllowedResource(allowedHost string, target *url.URL) bool {
	if target == nil || allowedHost == "" || target.User != nil || !strings.EqualFold(target.Host, allowedHost) {
		return false
	}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Path == "" {
		return false
	}
	return true
}

func xtreamSealAsset(cfg xtreamConfig, target *url.URL) (string, error) {
	payloadBytes, err := json.Marshal(xtreamAssetPayload{URL: target.String(), ExpiresAt: time.Now().Add(xtreamAssetLifetime).Unix()})
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(xtreamAssetKey(cfg))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, payloadBytes, []byte("glance-xtream-asset-v1"))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func xtreamOpenAsset(cfg xtreamConfig, token string) (*url.URL, error) {
	if token == "" || len(token) > 8192 {
		return nil, fmt.Errorf("invalid asset token")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, fmt.Errorf("invalid asset token")
	}
	block, err := aes.NewCipher(xtreamAssetKey(cfg))
	if err != nil {
		return nil, fmt.Errorf("invalid asset token")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(sealed) < gcm.NonceSize() {
		return nil, fmt.Errorf("invalid asset token")
	}
	nonce, ciphertext := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte("glance-xtream-asset-v1"))
	if err != nil {
		return nil, fmt.Errorf("invalid asset token")
	}
	var payload xtreamAssetPayload
	if json.Unmarshal(plaintext, &payload) != nil || payload.ExpiresAt < time.Now().Unix() {
		return nil, fmt.Errorf("expired asset token")
	}
	target, err := url.Parse(payload.URL)
	if err != nil || target.User != nil || target.Hostname() == "" || (target.Scheme != "http" && target.Scheme != "https") || target.Path == "" {
		return nil, fmt.Errorf("invalid asset URL")
	}
	return target, nil
}

func xtreamAssetKey(cfg xtreamConfig) []byte {
	key := sha256.Sum256([]byte("glance-xtream-asset-key-v1\x00" + cfg.base.String() + "\x00" + cfg.username + "\x00" + cfg.password))
	return key[:]
}

func xtreamClientForHost(baseClient *http.Client, host string) *http.Client {
	return xtreamClientForHosts(baseClient, []string{host})
}

func xtreamClientForHosts(baseClient *http.Client, hosts []string) *http.Client {
	allowed := make(map[string]struct{}, len(hosts))
	for _, host := range hosts {
		if host != "" {
			allowed[strings.ToLower(host)] = struct{}{}
		}
	}
	client := *baseClient
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		if request.URL.User != nil || (request.URL.Scheme != "http" && request.URL.Scheme != "https") {
			return http.ErrUseLastResponse
		}
		if _, ok := allowed[strings.ToLower(request.URL.Host)]; !ok {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return &client
}

// Follow provider-issued media redirects to public HTTP(S) hosts without
// turning the authenticated stream endpoint into a client-selected proxy.
func xtreamMediaClientForHosts(baseClient *http.Client, hosts []string) *http.Client {
	allowed := make(map[string]struct{}, len(hosts))
	for _, host := range hosts {
		if host != "" {
			allowed[strings.ToLower(host)] = struct{}{}
		}
	}
	client := *baseClient
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		if request.URL.User != nil || (request.URL.Scheme != "http" && request.URL.Scheme != "https") {
			return http.ErrUseLastResponse
		}
		if _, ok := allowed[strings.ToLower(request.URL.Host)]; ok || xtreamRedirectHostIsPublic(request.URL.Hostname()) {
			return nil
		}
		return http.ErrUseLastResponse
	}
	return &client
}

func xtreamRedirectHostIsPublic(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return false
	}
	ips := net.ParseIP(host)
	if ips != nil {
		return xtreamPublicIP(ips)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resolved, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil || len(resolved) == 0 {
		return false
	}
	for _, ip := range resolved {
		if !xtreamPublicIP(ip) {
			return false
		}
	}
	return true
}

func xtreamPublicIP(ip net.IP) bool {
	return ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified()
}

func xtreamMediaAllowedHosts(cfg xtreamConfig, initialHost string) []string {
	hosts := make([]string, 0, len(cfg.redirectHosts)+3)
	seen := make(map[string]struct{}, len(cfg.redirectHosts)+3)
	add := func(host string) {
		if host == "" {
			return
		}
		key := strings.ToLower(host)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		hosts = append(hosts, host)
	}
	add(initialHost)
	if cfg.base != nil {
		add(cfg.base.Host)
	}
	if cfg.streamBase != nil {
		add(cfg.streamBase.Host)
	}
	for _, host := range cfg.redirectHosts {
		add(host)
	}
	return hosts
}

func xtreamParseRedirectHosts(raw string) []string {
	var hosts []string
	seen := make(map[string]struct{})
	for _, item := range strings.Split(raw, ",") {
		host := strings.TrimSpace(item)
		if host == "" || strings.Contains(host, "://") {
			continue
		}
		parsed, err := url.Parse("//" + host)
		if err != nil || parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			continue
		}
		if port := parsed.Port(); port != "" {
			parsedPort, parseErr := strconv.Atoi(port)
			if parseErr != nil || parsedPort < 1 || parsedPort > 65535 {
				continue
			}
		}
		key := strings.ToLower(parsed.Host)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		hosts = append(hosts, parsed.Host)
	}
	return hosts
}

func xtreamWriteJSON(w http.ResponseWriter, value interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}
