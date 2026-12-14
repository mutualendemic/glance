package handler

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"glance/auth"
)

const rtpStreamUserAgent = "Mozilla/5.0 (X11; Linux x86_64; rv:161.0) Gecko/20100101 Firefox/161.0"

var (
	rtpProxyHTTPClient = &http.Client{Timeout: 45 * time.Second}
	rtpRangeRe         = regexp.MustCompile(`^bytes=[0-9]+-[0-9]*$`)
)

func rtpProxyRequestPath(r *http.Request) string {
	if r.URL.Path == "/api/rtp_stream_proxy" {
		if assetPath := strings.TrimPrefix(r.URL.Query().Get("rtp_path"), "/"); assetPath != "" {
			return "/api/streams/rtp/" + assetPath
		}
	}
	return r.URL.Path
}

// RTPDASHProxyHandler proxies only the allow-listed RTP DASH channels.
// This keeps the upstream playlist's required user-agent server-side and avoids
// exposing a general-purpose URL proxy to clients.
func RTPDASHProxyHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !auth.RequireAuth(w, r) {
		return
	}

	path := strings.TrimPrefix(rtpProxyRequestPath(r), "/api/streams/rtp/")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) != 2 {
		auth.WriteJSONError(w, http.StatusNotFound, "RTP stream asset not found")
		return
	}
	slug, asset := parts[0], parts[1]
	channel, ok := rtpDASHChannels[slug]
	if !ok || strings.Contains(asset, "/") || strings.ContainsAny(asset, `\\?#%`) {
		auth.WriteJSONError(w, http.StatusNotFound, "RTP stream asset not found")
		return
	}
	isManifest := asset == "manifest.mpd"
	if !isManifest && !rtpDASHAssetRe.MatchString(asset) {
		auth.WriteJSONError(w, http.StatusNotFound, "RTP stream asset not found")
		return
	}

	upstreamURL := "https://streaming-live.rtp.pt/" + channel.path + "/" + asset
	upstreamRequest, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL, nil)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, "unable to prepare RTP stream request")
		return
	}
	upstreamRequest.Header.Set("User-Agent", rtpStreamUserAgent)
	upstreamRequest.Header.Set("Accept", "*/*")
	if rangeHeader := r.Header.Get("Range"); rangeHeader != "" && rtpRangeRe.MatchString(rangeHeader) {
		upstreamRequest.Header.Set("Range", rangeHeader)
	}

	response, err := rtpProxyHTTPClient.Do(upstreamRequest)
	if err != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, "RTP stream source is temporarily unavailable")
		return
	}
	defer response.Body.Close()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if contentType := response.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	for _, header := range []string{"Content-Range", "Accept-Ranges", "Last-Modified"} {
		if value := response.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}

	if isManifest && response.StatusCode == http.StatusOK && r.Method == http.MethodGet {
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
		if readErr != nil || len(body) > 1<<20 {
			auth.WriteJSONError(w, http.StatusBadGateway, "RTP manifest could not be read")
			return
		}
		if !channel.protected && strings.Contains(strings.ToLower(string(body)), "contentprotection") {
			auth.WriteJSONError(w, http.StatusForbidden, "unexpected protected RTP stream")
			return
		}
		body, err = addRTPProxyBaseURL(body, slug)
		if err != nil {
			auth.WriteJSONError(w, http.StatusBadGateway, "RTP manifest format is not supported")
			return
		}
		w.Header().Set("Content-Type", "application/dash+xml; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.WriteHeader(response.StatusCode)
		_, _ = w.Write(body)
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

func addRTPProxyBaseURL(manifest []byte, slug string) ([]byte, error) {
	text := string(manifest)
	rootStart := strings.Index(text, "<MPD")
	if rootStart < 0 {
		return nil, fmt.Errorf("MPD root element not found")
	}
	rootEnd := strings.IndexByte(text[rootStart:], '>')
	if rootEnd < 0 {
		return nil, fmt.Errorf("MPD root element is incomplete")
	}
	insertAt := rootStart + rootEnd + 1
	baseURL := "<BaseURL>/api/streams/rtp/" + slug + "/</BaseURL>"
	return []byte(text[:insertAt] + baseURL + text[insertAt:]), nil
}
