package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"glance/auth"
	"glance/config"
	"glance/userdata"
)

var (
	userStockSymbolPattern = regexp.MustCompile(`^[A-Za-z0-9.^:=_-]{1,24}$`)
	userSourceIDPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	userXtreamCategoryID   = regexp.MustCompile(`^[0-9]{1,20}$`)
)

// settingsForRequest loads private settings for a Google-authenticated user.
// Local/PIN-only deployments continue using the embedded dashboard config.
func settingsForRequest(r *http.Request) (userdata.Settings, bool, error) {
	user, ok := auth.GoogleSession(r)
	if !ok {
		return userdata.Settings{}, false, nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	settings, err := userdata.GetSettings(ctx, user.ID)
	return settings, true, err
}

func applyUserSettings(cfg config.DashboardConfig, settings userdata.Settings) config.DashboardConfig {
	cfg.Units = settings.Units
	cfg.TimeFormat = settings.TimeFormat
	cfg.Cities = settings.Cities
	cfg.Stocks = settings.Stocks
	cfg.Slides = mergeSlideSettings(cfg.Slides, settings.Slides)
	countries := config.NormalizeCalendarCountries(settings.CalendarCountries)
	if len(countries) == 0 && settings.CalendarCountry != "" {
		countries = config.NormalizeCalendarCountries([]string{settings.CalendarCountry})
	}
	if len(countries) > 0 {
		cfg.Calendar.Countries = countries
		cfg.Calendar.Country = countries[0]
	}
	if len(settings.SectionOrder) > 0 {
		cfg.Carousel.SectionOrder = config.NormalizeDashboardSectionOrder(settings.SectionOrder)
	}
	return cfg
}

func mergeSlideSettings(base, overrides config.SlidesConfig) config.SlidesConfig {
	if overrides.Weather != nil {
		base.Weather = overrides.Weather
	}
	if overrides.Stocks != nil {
		base.Stocks = overrides.Stocks
	}
	if overrides.Calendar != nil {
		base.Calendar = overrides.Calendar
	}
	if overrides.World != nil {
		base.World = overrides.World
	}
	if overrides.News != nil {
		base.News = overrides.News
	}
	if overrides.Photos != nil {
		base.Photos = overrides.Photos
	}
	if overrides.Streams != nil {
		base.Streams = overrides.Streams
	}
	if overrides.Xtream != nil {
		base.Xtream = overrides.Xtream
	}
	return base
}

// SettingsHandler stores and retrieves the signed-in user's private dashboard settings.
func SettingsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, ok := auth.RequireGoogleUser(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()

	switch r.Method {
	case http.MethodGet:
		settings, err := userdata.GetSettings(ctx, user.ID)
		if err != nil {
			auth.WriteJSONError(w, http.StatusServiceUnavailable, "Unable to load your settings database")
			return
		}
		writeSettingsJSON(w, http.StatusOK, userdata.View(settings))
	case http.MethodPut:
		var settings userdata.Settings
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&settings); err != nil {
			auth.WriteJSONError(w, http.StatusBadRequest, "invalid settings body")
			return
		}
		for i, country := range settings.CalendarCountries {
			settings.CalendarCountries[i] = strings.ToUpper(strings.TrimSpace(country))
		}
		settings.CalendarCountry = strings.ToUpper(strings.TrimSpace(settings.CalendarCountry))
		if len(settings.CalendarCountries) == 0 && settings.CalendarCountry != "" {
			settings.CalendarCountries = []string{settings.CalendarCountry}
		}
		if len(settings.CalendarCountries) > 0 {
			settings.CalendarCountry = settings.CalendarCountries[0]
		}
		for i, section := range settings.SectionOrder {
			settings.SectionOrder[i] = strings.ToLower(strings.TrimSpace(section))
		}
		if err := validateUserSettings(settings); err != nil {
			auth.WriteJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := userdata.SaveSettings(ctx, user.ID, settings); err != nil {
			auth.WriteJSONError(w, http.StatusServiceUnavailable, "Unable to save settings. Check the database and CONFIG_ENCRYPTION_KEY configuration.")
			return
		}
		writeSettingsJSON(w, http.StatusOK, userdata.View(settings))
	default:
		w.Header().Set("Allow", "GET, PUT")
		auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func writeSettingsJSON(w http.ResponseWriter, status int, value interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func validateUserSettings(settings userdata.Settings) error {
	if settings.Units != "C" && settings.Units != "F" {
		return fmt.Errorf("units must be C or F")
	}
	if settings.TimeFormat != "24h" && settings.TimeFormat != "12h" {
		return fmt.Errorf("timeFormat must be 24h or 12h")
	}
	if len(settings.CalendarCountries) > 30 {
		return fmt.Errorf("calendarCountries may include at most 30 countries")
	}
	seenCalendarCountries := map[string]bool{}
	for _, country := range settings.CalendarCountries {
		if !config.IsSupportedCalendarCountry(country) {
			return fmt.Errorf("calendar country %q is not supported", country)
		}
		if seenCalendarCountries[country] {
			return fmt.Errorf("calendarCountries must not contain duplicates")
		}
		seenCalendarCountries[country] = true
	}
	if len(settings.CalendarCountries) == 0 && settings.CalendarCountry != "" && !config.IsSupportedCalendarCountry(settings.CalendarCountry) {
		return fmt.Errorf("calendarCountry is not supported")
	}
	if len(settings.SectionOrder) > 0 && len(settings.SectionOrder) != 8 {
		return fmt.Errorf("sectionOrder must include every dashboard section exactly once")
	}
	seenSections := map[string]bool{}
	for _, section := range settings.SectionOrder {
		if !config.IsSupportedDashboardSection(section) || seenSections[section] {
			return fmt.Errorf("sectionOrder must contain valid, unique dashboard sections")
		}
		seenSections[section] = true
	}
	if len(settings.Cities) == 0 || len(settings.Cities) > 30 {
		return fmt.Errorf("settings must include between 1 and 30 cities")
	}
	cityIDs := map[string]bool{}
	for _, city := range settings.Cities {
		id := strings.TrimSpace(city.ID)
		if id == "" || len(id) > 64 || cityIDs[id] {
			return fmt.Errorf("city IDs must be unique and non-empty")
		}
		cityIDs[id] = true
		if strings.TrimSpace(city.Name) == "" || city.Lat < -90 || city.Lat > 90 || city.Lon < -180 || city.Lon > 180 {
			return fmt.Errorf("city %q has invalid coordinates or name", city.Name)
		}
		if city.Timezone != "" {
			if _, err := time.LoadLocation(city.Timezone); err != nil {
				return fmt.Errorf("city %q has an invalid timezone", city.Name)
			}
		}
	}
	isEnabled := func(value *bool) bool { return value == nil || *value }
	if !isEnabled(settings.Slides.Weather) && !isEnabled(settings.Slides.Stocks) &&
		!isEnabled(settings.Slides.Calendar) && !isEnabled(settings.Slides.World) &&
		!isEnabled(settings.Slides.News) && !isEnabled(settings.Slides.Photos) &&
		!isEnabled(settings.Slides.Streams) && !isEnabled(settings.Slides.Xtream) {
		return fmt.Errorf("at least one dashboard section must remain enabled")
	}
	if len(settings.Stocks.Symbols) > 60 {
		return fmt.Errorf("a maximum of 60 stocks is allowed")
	}
	switch settings.Stocks.DefaultRange {
	case "1d", "1w", "1m", "ytd", "1y", "2y", "5y", "10y", "all", "":
	default:
		return fmt.Errorf("invalid default stock range")
	}
	stockIDs := map[string]bool{}
	for _, stock := range settings.Stocks.Symbols {
		symbol := strings.TrimSpace(stock.Symbol)
		if !userStockSymbolPattern.MatchString(symbol) || stockIDs[strings.ToUpper(symbol)] {
			return fmt.Errorf("stock symbols must be valid and unique")
		}
		stockIDs[strings.ToUpper(symbol)] = true
		if len(stock.Label) > 80 || len(stock.Name) > 120 {
			return fmt.Errorf("stock %q has an overly long label or name", symbol)
		}
		if stock.Format != "currency" && stock.Format != "points" && stock.Format != "yield" {
			return fmt.Errorf("stock %q has an invalid format", symbol)
		}
	}
	if len(settings.Feeds) > newsMaxFeeds {
		return fmt.Errorf("a maximum of %d RSS feeds is supported", newsMaxFeeds)
	}
	defaultFeeds := userdata.DefaultSettings().Feeds
	defaultFeedByID := make(map[string]userdata.FeedSource, len(defaultFeeds))
	for _, feed := range defaultFeeds {
		defaultFeedByID[feed.ID] = feed
	}
	for _, feed := range settings.Feeds {
		if defaultFeed, isDefault := defaultFeedByID[feed.ID]; isDefault && strings.TrimSpace(feed.Name) != strings.TrimSpace(defaultFeed.Name) {
			return fmt.Errorf("default RSS feed names cannot be changed")
		}
	}
	hasDefaultFeed := false
	for _, feed := range settings.Feeds {
		if _, isDefault := defaultFeedByID[feed.ID]; isDefault {
			hasDefaultFeed = true
			break
		}
	}
	if hasDefaultFeed {
		for id := range defaultFeedByID {
			found := false
			for _, feed := range settings.Feeds {
				if feed.ID == id {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("default RSS feeds cannot be removed")
			}
		}
	}
	if err := validateSourceIDs(len(settings.Feeds), func(i int) (string, string, error) { return settings.Feeds[i].ID, settings.Feeds[i].URL, nil }); err != nil {
		return fmt.Errorf("RSS feeds: %w", err)
	}
	if err := validateSourceIDs(len(settings.M3USources), func(i int) (string, string, error) { return settings.M3USources[i].ID, settings.M3USources[i].URL, nil }); err != nil {
		return fmt.Errorf("M3U sources: %w", err)
	}
	if err := validateSourceIDs(len(settings.Xtream), func(i int) (string, string, error) {
		source := settings.Xtream[i]
		if source.BaseURL != "" && !settingsURLValid(source.BaseURL) {
			return source.ID, "invalid", fmt.Errorf("invalid provider URL")
		}
		if source.StreamBaseURL != "" && !settingsHTTPSURLValid(source.StreamBaseURL) {
			return source.ID, "invalid", fmt.Errorf("secure stream URL must use HTTPS")
		}
		return source.ID, source.BaseURL, nil
	}); err != nil {
		return fmt.Errorf("Xtream sources: %w", err)
	}
	for _, source := range settings.Feeds {
		if strings.TrimSpace(source.Name) == "" || len(source.Name) > 120 || len(source.URL) > 2048 {
			return fmt.Errorf("RSS source names are required and URLs must not exceed 2048 characters")
		}
		if source.URL != "" && !settingsURLValid(source.URL) {
			return fmt.Errorf("RSS source %q must use HTTP(S)", source.Name)
		}
	}
	for _, source := range settings.M3USources {
		if strings.TrimSpace(source.Name) == "" || len(source.Name) > 120 || len(source.URL) > 2048 {
			return fmt.Errorf("M3U source names are required and URLs must not exceed 2048 characters")
		}
		if source.URL != "" && !settingsURLValid(source.URL) {
			return fmt.Errorf("M3U source %q must use HTTP(S)", source.Name)
		}
	}
	for _, source := range settings.Xtream {
		if strings.TrimSpace(source.Name) == "" || len(source.Name) > 120 || len(source.BaseURL) > 2048 || len(source.StreamBaseURL) > 2048 || len(source.Username) > 256 || len(source.Password) > 256 {
			return fmt.Errorf("Xtream source names are required; provider fields exceed their maximum length")
		}
		if len(source.CategoryIDs) > 500 {
			return fmt.Errorf("Xtream category selection exceeds 500 categories")
		}
		seenCategories := map[string]bool{}
		for _, id := range source.CategoryIDs {
			id = strings.TrimSpace(id)
			if !userXtreamCategoryID.MatchString(id) || seenCategories[id] {
				return fmt.Errorf("Xtream category IDs must be unique numeric IDs")
			}
			seenCategories[id] = true
		}
	}
	return nil
}

func validateSourceIDs(count int, get func(int) (string, string, error)) error {
	if count > 40 {
		return fmt.Errorf("maximum of 40 sources exceeded")
	}
	seen := map[string]bool{}
	for i := 0; i < count; i++ {
		id, _, err := get(i)
		if err != nil {
			return err
		}
		id = strings.TrimSpace(id)
		if !userSourceIDPattern.MatchString(id) || seen[id] {
			return fmt.Errorf("source IDs must be unique and use letters, numbers, underscores, or hyphens")
		}
		seen[id] = true
	}
	return nil
}

func settingsURLValid(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != "" && parsed.User == nil
}

func settingsHTTPSURLValid(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == ""
}

// publicSourceHTTPClient safely fetches user-supplied feed and playlist URLs.
// Resolve at connection time, reject any private/reserved DNS answer, and dial
// the validated IP directly to avoid DNS rebinding between validation and use.
var publicSourceTransport = newPublicSourceTransport()

func publicSourceHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: publicSourceTransport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
				return http.ErrUseLastResponse
			}
			_, err := resolvePublicSourceHost(req.Context(), req.URL.Hostname())
			if err != nil {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func newPublicSourceTransport() *http.Transport {
	baseTransport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		baseTransport = &http.Transport{}
	}
	transport := baseTransport.Clone()
	transport.Proxy = nil // Never allow an environment proxy to bypass destination checks.
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := resolvePublicSourceHost(ctx, host)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range ips {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("no public address available")
		}
		return nil, lastErr
	}
	return transport
}

func resolvePublicSourceHost(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" || strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return nil, fmt.Errorf("private source hosts are not allowed")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !isPublicSourceIP(ip) {
			return nil, fmt.Errorf("private source hosts are not allowed")
		}
		return []net.IP{ip}, nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	resolved, err := net.DefaultResolver.LookupIP(lookupCtx, "ip", host)
	if err != nil || len(resolved) == 0 {
		return nil, fmt.Errorf("source host could not be resolved")
	}
	for _, ip := range resolved {
		if !isPublicSourceIP(ip) {
			return nil, fmt.Errorf("private source hosts are not allowed")
		}
	}
	return resolved, nil
}

func isPublicSourceIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ipv4 := ip.To4(); ipv4 != nil {
		ip = ipv4
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	// Go treats shared address space and several documentation/reserved IPv4
	// blocks as globally-unicast; none are valid public source destinations.
	reserved := []string{"100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32"}
	for _, raw := range reserved {
		_, block, _ := net.ParseCIDR(raw)
		if block.Contains(ip) {
			return false
		}
	}
	return true
}
