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
	"log"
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

const xtreamMaxAPIBytes = 8 << 20

var (
	xtreamIDRe            = regexp.MustCompile(`^[0-9]+$`)
	xtreamAPIClient       = &http.Client{Timeout: 15 * time.Second}
	xtreamStreamClient    = publicSourceHTTPClient(55 * time.Second)
	xtreamStreamBaseMu    sync.Mutex
	xtreamStreamBaseCache = map[string]xtreamStreamBaseEntry{}
	xtreamProxyKeyOnce    sync.Once
	xtreamProxySecretKey  []byte
	xtreamProxyKeyErr     error
	xtreamURIAttributeRE  = regexp.MustCompile(`URI="([^"]+)"`)
)

type xtreamStreamBaseEntry struct {
	base      *url.URL
	expiresAt time.Time
}

type xtreamConfig struct {
	base         *url.URL
	streamBase   *url.URL
	username     string
	password     string
	streamFormat string
	sourceID     string
	userSource   bool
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

// XtreamHandler serves authenticated provider metadata and proxies HLS media through the same origin.
func XtreamHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !auth.RequireAuth(w, r) {
		if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("action")), "stream") {
			log.Printf("[xtream/auth] rejected stream request")
		}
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
			userSources = append(userSources, userdata.XtreamSourceStatus{ID: source.ID, Name: source.Name, Enabled: source.Enabled, Configured: isConfigured, BaseURL: source.BaseURL, StreamBaseURL: source.StreamBaseURL, CategoriesConfigured: source.CategoriesConfigured, CategoryIDs: append([]string(nil), source.CategoryIDs...)})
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
	if r.Method == http.MethodPost && action == "save_categories" {
		user, signedIn := auth.GoogleSession(r)
		if !signedIn {
			auth.WriteJSONError(w, http.StatusUnauthorized, "Google sign-in is required to save Xtream categories")
			return
		}
		var input struct {
			SourceID             string   `json:"sourceId"`
			CategoriesConfigured bool     `json:"categoriesConfigured"`
			CategoryIDs          []string `json:"categoryIds"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input); err != nil {
			auth.WriteJSONError(w, http.StatusBadRequest, "invalid category selection")
			return
		}
		input.SourceID = strings.TrimSpace(input.SourceID)
		if input.SourceID == "" || len(input.CategoryIDs) > 500 {
			auth.WriteJSONError(w, http.StatusBadRequest, "invalid Xtream source or category selection")
			return
		}
		seen := map[string]bool{}
		for _, id := range input.CategoryIDs {
			id = strings.TrimSpace(id)
			if !xtreamIDRe.MatchString(id) || seen[id] {
				auth.WriteJSONError(w, http.StatusBadRequest, "category IDs must be unique numeric IDs")
				return
			}
			seen[id] = true
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		userSettings, err := userdata.GetSettings(ctx, user.ID)
		if err != nil {
			auth.WriteJSONError(w, http.StatusServiceUnavailable, "Unable to load your dashboard settings")
			return
		}
		found := false
		for i := range userSettings.Xtream {
			if userSettings.Xtream[i].ID == input.SourceID {
				userSettings.Xtream[i].CategoriesConfigured = input.CategoriesConfigured
				userSettings.Xtream[i].CategoryIDs = append([]string(nil), input.CategoryIDs...)
				found = true
				break
			}
		}
		if !found {
			auth.WriteJSONError(w, http.StatusBadRequest, "unknown Xtream source")
			return
		}
		if err := userdata.SaveSettings(ctx, user.ID, userSettings); err != nil {
			auth.WriteJSONError(w, http.StatusServiceUnavailable, "Unable to save Xtream category selection")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodPost {
		auth.WriteJSONError(w, http.StatusBadRequest, "unknown Xtream action")
		return
	}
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
		xtreamServeStream(w, r, cfg)
	default:
		auth.WriteJSONError(w, http.StatusBadRequest, "unknown Xtream action")
	}
}

type xtreamProxyResource struct {
	SourceID  string `json:"sourceId"`
	AccountID string `json:"accountId,omitempty"`
	URL       string `json:"url"`
}

func xtreamAccountID(r *http.Request) string {
	user, ok := auth.GoogleSession(r)
	if !ok {
		return ""
	}
	return user.ID
}

func xtreamProxyStreamURL(sourceID, streamID string) string {
	query := url.Values{"action": {"stream"}, "stream_id": {streamID}}
	if sourceID != "" {
		query.Set("source_id", sourceID)
	}
	return "/api/xtream?" + query.Encode()
}

func xtreamProxyKey() ([]byte, error) {
	xtreamProxyKeyOnce.Do(func() {
		secret := strings.TrimSpace(os.Getenv("GLANCE_SESSION_SECRET"))
		if secret == "" {
			secret = strings.TrimSpace(os.Getenv("CONFIG_ENCRYPTION_KEY"))
		}
		if secret == "" {
			if strings.TrimSpace(os.Getenv("VERCEL")) != "" {
				xtreamProxyKeyErr = fmt.Errorf("GLANCE_SESSION_SECRET is required for Xtream stream proxy tokens")
				return
			}
			// Local dev only: use a per-process key. Vercel has a stable configured secret.
			key := make([]byte, 32)
			if _, err := rand.Read(key); err != nil {
				xtreamProxyKeyErr = err
				return
			}
			xtreamProxySecretKey = key
			return
		}
		derived := sha256.Sum256([]byte("glance-xtream-proxy-v1\x00" + secret))
		xtreamProxySecretKey = derived[:]
	})
	return xtreamProxySecretKey, xtreamProxyKeyErr
}

func sealXtreamProxyResource(resource xtreamProxyResource) (string, error) {
	key, err := xtreamProxyKey()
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
	plain, err := json.Marshal(resource)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plain, []byte("glance-xtream-proxy-v1"))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func openXtreamProxyResource(token string) (xtreamProxyResource, error) {
	key, err := xtreamProxyKey()
	if err != nil {
		return xtreamProxyResource{}, err
	}
	sealed, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return xtreamProxyResource{}, fmt.Errorf("invalid stream resource")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return xtreamProxyResource{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return xtreamProxyResource{}, err
	}
	if len(sealed) < gcm.NonceSize() {
		return xtreamProxyResource{}, fmt.Errorf("invalid stream resource")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte("glance-xtream-proxy-v1"))
	if err != nil {
		return xtreamProxyResource{}, fmt.Errorf("invalid stream resource")
	}
	var resource xtreamProxyResource
	if err := json.Unmarshal(plain, &resource); err != nil {
		return xtreamProxyResource{}, fmt.Errorf("invalid stream resource")
	}
	return resource, nil
}

func xtreamProxyResourceURL(sourceID, accountID string, target *url.URL) (string, error) {
	token, err := sealXtreamProxyResource(xtreamProxyResource{SourceID: sourceID, AccountID: accountID, URL: target.String()})
	if err != nil {
		return "", err
	}
	query := url.Values{"action": {"stream"}, "resource": {token}}
	if sourceID != "" {
		query.Set("source_id", sourceID)
	}
	return "/api/xtream?" + query.Encode(), nil
}

func xtreamServeStream(w http.ResponseWriter, r *http.Request, cfg xtreamConfig) {
	accountID := xtreamAccountID(r)
	var target *url.URL
	if token := strings.TrimSpace(r.URL.Query().Get("resource")); token != "" {
		resource, err := openXtreamProxyResource(token)
		if err != nil || resource.SourceID != cfg.sourceID || resource.AccountID != accountID {
			auth.WriteJSONError(w, http.StatusBadRequest, "invalid stream resource")
			return
		}
		target, err = url.Parse(resource.URL)
		if err != nil || target.Hostname() == "" || target.User != nil || (target.Scheme != "http" && target.Scheme != "https") {
			auth.WriteJSONError(w, http.StatusBadRequest, "invalid stream resource")
			return
		}
	} else {
		if cfg.streamFormat != "m3u8" {
			auth.WriteJSONError(w, http.StatusNotImplemented, "Vercel Xtream proxy requires HLS (m3u8) streams")
			return
		}
		streamID := strings.TrimSpace(r.URL.Query().Get("stream_id"))
		if !xtreamIDRe.MatchString(streamID) {
			auth.WriteJSONError(w, http.StatusBadRequest, "invalid stream id")
			return
		}
		target = xtreamStreamURLAtBase(cfg, xtreamResolveStreamBase(cfg), streamID)
	}

	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, "unable to request stream")
		return
	}
	request.Header.Set("User-Agent", "Mozilla/5.0")
	request.Header.Set("Accept", "*/*")
	for _, header := range []string{"Range", "If-Range"} {
		if value := r.Header.Get(header); value != "" {
			request.Header.Set(header, value)
		}
	}
	response, err := xtreamStreamClient.Do(request)
	if err != nil {
		log.Printf("[xtream/stream] upstream fetch failed: %v", err)
		auth.WriteJSONError(w, http.StatusBadGateway, "unable to fetch Xtream stream")
		return
	}
	defer response.Body.Close()
	w.Header().Set("Cache-Control", "private, no-store")
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
			log.Printf("[xtream/upstream] provider rejected media request with status %d", response.StatusCode)
		}
		w.WriteHeader(response.StatusCode)
		return
	}

	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	if path.Ext(strings.ToLower(response.Request.URL.Path)) == ".m3u8" || strings.Contains(contentType, "mpegurl") {
		body, err := io.ReadAll(io.LimitReader(response.Body, xtreamMaxAPIBytes+1))
		if err != nil || len(body) > xtreamMaxAPIBytes {
			auth.WriteJSONError(w, http.StatusBadGateway, "Xtream playlist is too large")
			return
		}
		rewritten, err := rewriteXtreamPlaylist(string(body), response.Request.URL, cfg.sourceID, accountID)
		if err != nil {
			log.Printf("[xtream/stream] playlist rewrite failed: %v", err)
			auth.WriteJSONError(w, http.StatusBadGateway, "unable to prepare Xtream playlist")
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, rewritten)
		return
	}

	for _, header := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if value := response.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	if _, err := io.Copy(w, response.Body); err != nil {
		log.Printf("[xtream/stream] client stream ended: %v", err)
	}
}

func rewriteXtreamPlaylist(manifest string, base *url.URL, sourceID, accountID string) (string, error) {
	manifest = strings.TrimPrefix(manifest, "\uFEFF")
	lines := strings.Split(manifest, "\n")
	rewriteURI := func(raw string) (string, error) {
		target, err := base.Parse(strings.TrimSpace(raw))
		if err != nil {
			if parseErr, ok := err.(*url.Error); ok {
				return "", fmt.Errorf("invalid playlist URI syntax: %v", parseErr.Err)
			}
			return "", fmt.Errorf("invalid playlist URI syntax")
		}
		if target.User != nil {
			return "", fmt.Errorf("playlist URI contains user info")
		}
		if target.Hostname() == "" || (target.Scheme != "http" && target.Scheme != "https") {
			return "", fmt.Errorf("unsupported playlist URI scheme %q", target.Scheme)
		}
		return xtreamProxyResourceURL(sourceID, accountID, target)
	}
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			matches := xtreamURIAttributeRE.FindAllStringSubmatch(line, -1)
			for _, match := range matches {
				proxyURL, err := rewriteURI(match[1])
				if err != nil {
					return "", fmt.Errorf("playlist line %d: %w", i+1, err)
				}
				line = strings.Replace(line, match[1], proxyURL, 1)
			}
			lines[i] = line
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		proxyURL, err := rewriteURI(trimmed)
		if err != nil {
			return "", fmt.Errorf("playlist line %d: %w", i+1, err)
		}
		prefix := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		suffix := line[len(strings.TrimRight(line, " \t\r")):]
		lines[i] = prefix + proxyURL + suffix
	}
	return strings.Join(lines, "\n"), nil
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
	return xtreamConfig{base: base, streamBase: streamBase, username: username, password: password, streamFormat: streamFormat}, true
}

func loadXtreamSourceConfig(source userdata.XtreamSource) (xtreamConfig, bool) {
	base, ok := parseXtreamBaseURL(strings.TrimSpace(source.BaseURL))
	if !ok || !xtreamRedirectHostIsPublic(base.Hostname()) || strings.TrimSpace(source.Username) == "" || strings.TrimSpace(source.Password) == "" {
		return xtreamConfig{}, false
	}
	var streamBase *url.URL
	if strings.TrimSpace(source.StreamBaseURL) != "" {
		streamBase, ok = parseXtreamBaseURL(strings.TrimSpace(source.StreamBaseURL))
		if !ok || streamBase.Scheme != "https" || !xtreamRedirectHostIsPublic(streamBase.Hostname()) {
			return xtreamConfig{}, false
		}
	}
	return xtreamConfig{base: base, streamBase: streamBase, username: source.Username, password: source.Password, streamFormat: "m3u8", sourceID: source.ID, userSource: true}, true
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
		streamURL := xtreamProxyStreamURL(cfg.sourceID, id)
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
	fullGuide := r.URL.Query().Get("full") == "1"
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
	if fullGuide {
		query = url.Values{"action": {"get_simple_data_table"}, "stream_id": {streamID}}
	}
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
	cacheKey := fmt.Sprintf("%x", xtreamStreamBaseCacheKey(cfg))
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

func xtreamStreamBaseCacheKey(cfg xtreamConfig) []byte {
	key := sha256.Sum256([]byte("glance-xtream-stream-base-v1\x00" + cfg.base.String() + "\x00" + cfg.username + "\x00" + cfg.password))
	return key[:]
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

func xtreamWriteJSON(w http.ResponseWriter, value interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}
