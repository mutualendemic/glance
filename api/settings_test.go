package handler

import (
	"net"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"glance/config"
	"glance/userdata"
)

func TestApplyUserSettingsKeepsStaticDefaultsAndOverridesEditableValues(t *testing.T) {
	base, _, _, err := config.LoadNormalizedConfig()
	if err != nil {
		t.Fatal(err)
	}
	baseNightMode := base.NightMode
	disabled := false
	custom := userdata.Settings{
		SectionOrder:      []string{"news", "weather", "stocks", "calendar", "world", "photos", "streams", "xtream"},
		CalendarCountries: []string{"PT", "US"},
		Units:             "F",
		TimeFormat:        "12h",
		Cities:            []config.CityConfig{{ID: "home", Name: "Home", Lat: 10, Lon: 20, Timezone: "UTC"}},
		Stocks:            config.StocksConfig{DefaultRange: "1m", Symbols: []config.StockSymbolConfig{{Symbol: "AAPL", Label: "Apple", Name: "Apple Inc.", Format: "currency"}}},
		Slides:            config.SlidesConfig{Stocks: &disabled, Photos: &disabled},
	}
	got := applyUserSettings(base, custom)
	if got.Units != "F" || got.TimeFormat != "12h" || !reflect.DeepEqual(got.Calendar.Countries, []string{"PT", "US"}) || !reflect.DeepEqual(got.Carousel.SectionOrder, custom.SectionOrder) || !reflect.DeepEqual(got.Cities, custom.Cities) || !reflect.DeepEqual(got.Stocks, custom.Stocks) {
		t.Fatalf("user config values were not applied: %+v", got)
	}
	if got.NightMode != baseNightMode || got.Carousel.AutoRotate != base.Carousel.AutoRotate {
		t.Fatal("fields users have not customized should continue to use static defaults")
	}
	if got.Slides.Stocks == nil || *got.Slides.Stocks || got.Slides.Photos == nil || *got.Slides.Photos || got.Slides.Weather == nil || !*got.Slides.Weather {
		t.Fatal("section overrides should apply while unspecified sections keep static defaults")
	}
}

func TestCalendarCountriesOverrideStaticDefaultAndRejectUnsupportedCodes(t *testing.T) {
	base, _, _, err := config.LoadNormalizedConfig()
	if err != nil {
		t.Fatal(err)
	}
	base = applyUserSettings(base, userdata.Settings{CalendarCountries: []string{"pt", "us"}})
	if base.Calendar.Country != "PT" || !reflect.DeepEqual(base.Calendar.Countries, []string{"PT", "US"}) {
		t.Fatalf("expected selected countries to override the static default, got %+v", base.Calendar.Countries)
	}
	settings := userdata.Settings{
		Units: "C", TimeFormat: "24h", CalendarCountries: []string{"PT", "XX"},
		Cities: []config.CityConfig{{ID: "home", Name: "Home", Lat: 0, Lon: 0, Timezone: "UTC"}},
	}
	if err := validateUserSettings(settings); err == nil {
		t.Fatal("expected unsupported public-holiday country to be rejected")
	}
	settings.CalendarCountries = []string{"PT"}
	settings.SectionOrder = []string{"weather", "weather", "calendar", "world", "news", "photos", "streams", "xtream"}
	if err := validateUserSettings(settings); err == nil {
		t.Fatal("expected duplicate dashboard section order to be rejected")
	}
}

func TestUserNewsFeedConfigsOnlyUsesEnabledFeedsAndHonorsDisplayLimit(t *testing.T) {
	feeds := []userdata.FeedSource{
		{ID: "disabled", Name: "Disabled", URL: "https://disabled.example/rss", Enabled: false},
		{ID: "one", Name: "One", URL: "https://one.example/rss", Enabled: true},
		{ID: "two", Name: "Two", URL: "https://two.example/rss", Enabled: true},
		{ID: "three", Name: "Three", URL: "https://three.example/rss", Enabled: true},
		{ID: "four", Name: "Four", URL: "https://four.example/rss", Enabled: true},
		{ID: "five", Name: "Five", URL: "https://five.example/rss", Enabled: true},
		{ID: "invalid", Name: "Invalid", URL: "file:///etc/passwd", Enabled: true},
	}
	got := userNewsFeedConfigs(feeds)
	if len(got) != 5 || got[0].Name != "One" || got[len(got)-1].Name != "Five" {
		t.Fatalf("unexpected effective RSS sources: %+v", got)
	}
}

func TestPublicSourceIPRejectsLocalAndReservedAddresses(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.0.1", "192.0.2.1", "::1", "fc00::1", "fe80::1"} {
		if isPublicSourceIP(net.ParseIP(raw)) {
			t.Errorf("private/reserved address %s was allowed", raw)
		}
	}
	if !isPublicSourceIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("public address 8.8.8.8 was rejected")
	}
}

func TestPublicSourceHTTPClientBlocksDirectPrivateAddresses(t *testing.T) {
	client := publicSourceHTTPClient(time.Second)
	if _, err := client.Get("http://127.0.0.1:9/secret"); err == nil {
		t.Fatal("expected user-source client to reject loopback")
	}
}

func TestPersonalArticleFetchRejectsPrivateAddresses(t *testing.T) {
	_, _, err := fetchArticleTextWithClient("http://127.0.0.1/metadata", publicSourceHTTPClient(time.Second))
	if err == nil {
		t.Fatal("expected personalized article fetch to reject loopback")
	}
}

func TestSettingsValidationRejectsUnsafeSourceIDs(t *testing.T) {
	settings := userdata.Settings{
		Units: "C", TimeFormat: "24h",
		Cities: []config.CityConfig{{ID: "home", Name: "Home", Lat: 0, Lon: 0, Timezone: "UTC"}},
		Feeds:  []userdata.FeedSource{{ID: "feed/1", Name: "News", URL: "https://example.com/rss", Enabled: true}},
	}
	if err := validateUserSettings(settings); err == nil {
		t.Fatal("expected source ID with slash to be rejected")
	}
	settings.Feeds[0].ID = "feed-1"
	if err := validateUserSettings(settings); err != nil {
		t.Fatalf("expected valid settings, got %v", err)
	}
}

func TestSettingsValidationProtectsDefaultRSSFeeds(t *testing.T) {
	t.Setenv("NEWS_FEEDS", "")
	defaults := userdata.DefaultSettings().Feeds
	settings := userdata.Settings{
		Units: "C", TimeFormat: "24h",
		Cities: []config.CityConfig{{ID: "home", Name: "Home", Lat: 0, Lon: 0, Timezone: "UTC"}},
		Feeds:  append([]userdata.FeedSource(nil), defaults...),
	}
	settings.Feeds = settings.Feeds[:len(settings.Feeds)-1]
	if err := validateUserSettings(settings); err == nil {
		t.Fatal("expected removal of a default RSS feed to be rejected")
	}

	settings.Feeds = append([]userdata.FeedSource(nil), defaults...)
	settings.Feeds[0].Name = "Renamed Default"
	if err := validateUserSettings(settings); err == nil {
		t.Fatal("expected renaming a default RSS feed to be rejected")
	}
}

func TestPersonalXtreamUsesSubmittedSourceInsteadOfLegacyEnvironment(t *testing.T) {
	t.Setenv("XTREAM_BASE_URL", "https://legacy.example")
	t.Setenv("XTREAM_USERNAME", "legacy-user")
	t.Setenv("XTREAM_PASSWORD", "legacy-password")
	source := userdata.XtreamSource{ID: "provider-1", BaseURL: "http://8.8.8.8:8080", StreamBaseURL: "https://1.1.1.1:8443", Username: "personal-user", Password: "personal-password", Enabled: true}
	cfg, ok := loadXtreamSourceConfig(source)
	if !ok || cfg.sourceID != source.ID || cfg.base.Host != "8.8.8.8:8080" || cfg.streamBase == nil || cfg.streamBase.Host != "1.1.1.1:8443" || cfg.username != source.Username || cfg.password != source.Password {
		t.Fatalf("personal Xtream provider was not selected: configured=%v cfg=%+v", ok, cfg)
	}
}

func TestSettingsValidationAllowsColonInStockSymbols(t *testing.T) {
	settings := userdata.Settings{
		Units: "C", TimeFormat: "24h",
		Cities: []config.CityConfig{{ID: "home", Name: "Home", Lat: 0, Lon: 0, Timezone: "UTC"}},
		Stocks: config.StocksConfig{Symbols: []config.StockSymbolConfig{{Symbol: "BTC:USD", Label: "Bitcoin", Format: "currency"}}},
	}
	if err := validateUserSettings(settings); err != nil {
		t.Fatalf("expected colon-containing stock symbol to be valid: %v", err)
	}
}

func TestSettingsValidationRequiresAtLeastOneEnabledSection(t *testing.T) {
	disabled := false
	settings := userdata.Settings{
		Units: "C", TimeFormat: "24h",
		Cities: []config.CityConfig{{ID: "home", Name: "Home", Lat: 0, Lon: 0, Timezone: "UTC"}},
		Slides: config.SlidesConfig{Weather: &disabled, Stocks: &disabled, Calendar: &disabled, World: &disabled, News: &disabled, Photos: &disabled, Streams: &disabled, Xtream: &disabled},
	}
	if err := validateUserSettings(settings); err == nil {
		t.Fatal("expected settings with every section disabled to be rejected")
	}
}

func TestSettingsHandlerRequiresGoogleSession(t *testing.T) {
	t.Setenv("GLANCE_SESSION_SECRET", "test-session-secret-0123456789abcdef")
	request := httptest.NewRequest("GET", "/api/settings", nil)
	response := httptest.NewRecorder()
	SettingsHandler(response, request)
	if response.Code != 401 {
		t.Fatalf("expected unauthenticated settings request to fail, got %d", response.Code)
	}
}
