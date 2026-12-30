package userdata

import (
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"glance/config"
)

func TestDefaultSettingsCopyStaticSetupButNeverXtreamCredentials(t *testing.T) {
	t.Setenv("NEWS_FEEDS", "")
	// Legacy server-wide Xtream values must never become a user's own source.
	t.Setenv("XTREAM_BASE_URL", "https://legacy.example")
	t.Setenv("XTREAM_USERNAME", "legacy-user")
	t.Setenv("XTREAM_PASSWORD", "legacy-password")

	static, _, _, err := config.LoadNormalizedConfig()
	if err != nil {
		t.Fatal(err)
	}
	settings := DefaultSettings()
	if settings.Units != static.Units || settings.CalendarCountry != "PT" || settings.CalendarCountry != static.Calendar.Country || !reflect.DeepEqual(settings.CalendarCountries, static.Calendar.Countries) || settings.TimeFormat != static.TimeFormat ||
		!reflect.DeepEqual(settings.Cities, static.Cities) || !reflect.DeepEqual(settings.Stocks, static.Stocks) ||
		!reflect.DeepEqual(settings.Slides, static.Slides) {
		t.Fatal("new user settings should copy the static dashboard defaults")
	}
	if len(settings.Feeds) == 0 || len(settings.M3USources) == 0 {
		t.Fatal("default settings should include RSS and M3U sources")
	}
	wantFeeds := []struct{ name, url string }{
		{"Hacker News", "https://hnrss.org/frontpage"},
		{"Google News Portugal", "https://news.google.com/rss/headlines/section/geo/Portugal?hl=pt-PT&gl=PT&ceid=PT:pt"},
		{"Google News World", "https://news.google.com/rss/headlines/section/topic/WORLD?hl=pt-PT&gl=PT&ceid=PT:pt"},
		{"Krebs on Security", "https://krebsonsecurity.com/feed/"},
		{"Quanta Magazine", "https://www.quantamagazine.org/feed/"},
		{"Simon Willison", "https://simonwillison.net/atom/everything/"},
		{"POLITICO Europe", "https://www.politico.eu/feed/"},
		{"Bloomberg", "https://feeds.bloomberg.com/markets/news.rss"},
	}
	if len(settings.Feeds) != len(wantFeeds) {
		t.Fatalf("default RSS feeds = %d, want %d", len(settings.Feeds), len(wantFeeds))
	}
	for i, want := range wantFeeds {
		if settings.Feeds[i].Name != want.name || settings.Feeds[i].URL != want.url || !settings.Feeds[i].Enabled {
			t.Fatalf("default RSS feed %d = %#v, want %s %s", i, settings.Feeds[i], want.name, want.url)
		}
	}
	if settings.M3USources[0].URL != defaultM3UURL {
		t.Fatalf("default M3U source = %q, want static playlist %q", settings.M3USources[0].URL, defaultM3UURL)
	}
	if settings.Slides.Photos == nil || *settings.Slides.Photos || settings.Slides.Xtream == nil || *settings.Slides.Xtream {
		t.Fatal("Photos and Xtream should be hidden in new-user defaults")
	}
	if len(settings.Xtream) != 0 {
		t.Fatalf("new users should not inherit Xtream credentials: %#v", settings.Xtream)
	}
}

func TestDefaultNewsFeeds(t *testing.T) {
	feeds := DefaultNewsFeeds()
	want := []string{"Hacker News", "Google News Portugal", "Google News World", "Krebs on Security", "Quanta Magazine", "Simon Willison", "POLITICO Europe", "Bloomberg"}
	if len(feeds) != len(want) {
		t.Fatalf("default news feeds = %d, want %d", len(feeds), len(want))
	}
	for i, name := range want {
		if feeds[i].Name != name || !feeds[i].Enabled {
			t.Fatalf("default news feed %d = %#v, want %q", i, feeds[i], name)
		}
	}
}

func TestLegacyDefaultFeedSetDetection(t *testing.T) {
	legacy := []FeedSource{
		{Name: "Hacker News", URL: "https://hnrss.org/frontpage", Enabled: true},
		{Name: "Google News Portugal", URL: "https://news.google.com/rss/headlines/section/geo/Portugal?hl=pt-PT&gl=PT&ceid=PT:pt", Enabled: true},
		{Name: "Google News World", URL: "https://news.google.com/rss/headlines/section/topic/WORLD?hl=pt-PT&gl=PT&ceid=PT:pt", Enabled: true},
		{Name: "Bloomberg", URL: "https://feeds.bloomberg.com/markets/news.rss", Enabled: true},
	}
	if !isLegacyDefaultFeedSet(legacy) {
		t.Fatal("legacy default feed set should be detected")
	}
	legacy[0].URL = "https://example.com/custom.xml"
	if isLegacyDefaultFeedSet(legacy) {
		t.Fatal("custom feed set should not be replaced")
	}

	currentFour := []FeedSource{
		{Name: "Krebs on Security", URL: "https://krebsonsecurity.com/feed/", Enabled: true},
		{Name: "Quanta Magazine", URL: "https://www.quantamagazine.org/feed/", Enabled: true},
		{Name: "Simon Willison", URL: "https://simonwillison.net/atom/everything/", Enabled: true},
		{Name: "POLITICO Europe", URL: "https://www.politico.eu/feed/", Enabled: true},
	}
	if !isLegacyDefaultFeedSet(currentFour) {
		t.Fatal("current 4-feed default set should be upgraded to 7 feeds")
	}
}

func TestDefaultSettingsAlwaysIncludeAllBuiltInFeeds(t *testing.T) {
	t.Setenv("NEWS_FEEDS", `[{"name":"Hacker News","url":"https://hnrss.org/frontpage"},{"name":"World","url":"https://example.com/world.xml"}]`)
	settings := DefaultSettings()
	if len(settings.Feeds) != 8 {
		t.Fatalf("expected all eight built-in feeds, got %d feeds: %#v", len(settings.Feeds), settings.Feeds)
	}
	if settings.Feeds[0].Name != "Hacker News" || settings.Feeds[7].Name != "Bloomberg" {
		t.Fatalf("unexpected built-in feed list: %#v", settings.Feeds)
	}
}

func TestMergeDefaultNewsFeedsAddsMissingBuiltInsAndKeepsPreferences(t *testing.T) {
	saved := []FeedSource{
		{ID: "default-krebs-on-security", Name: "Old name", URL: "https://krebsonsecurity.com/feed/", Enabled: false},
		{ID: "default-simon-willison", Name: "Simon Willison", URL: "https://simonwillison.net/atom/everything/", Enabled: true},
		{ID: "feed-custom", Name: "My feed", URL: "https://example.com/rss", Enabled: true},
	}
	merged := mergeDefaultNewsFeeds(saved)
	if len(merged) != 9 {
		t.Fatalf("expected eight defaults plus one custom feed, got %d", len(merged))
	}
	if merged[3].Name != "Krebs on Security" || merged[3].Enabled {
		t.Fatalf("expected canonical default name and saved disabled preference, got %+v", merged[3])
	}
	if merged[len(merged)-1].ID != "feed-custom" {
		t.Fatalf("expected custom feed to remain in list, got %+v", merged[len(merged)-1])
	}
}

func TestLegacySettingsInheritStaticSectionVisibility(t *testing.T) {
	static := DefaultSettings().Slides
	decoded, err := decodeSettings(storedSettings{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded.Slides, static) {
		t.Fatal("legacy user settings should inherit static section visibility")
	}
}

func TestEncryptedSourcesRoundTripWithoutPersistingSecretsInPlaintext(t *testing.T) {
	key := strings.Repeat("a", 32)
	t.Setenv("CONFIG_ENCRYPTION_KEY", hex.EncodeToString([]byte(key)))
	settings := Settings{
		Units: "C", CalendarCountries: []string{"PT", "US"}, SectionOrder: []string{"news", "weather", "stocks", "calendar", "world", "photos", "streams", "xtream"}, TimeFormat: "24h",
		Cities:     []config.CityConfig{{ID: "oeiras", Name: "Oeiras", Lat: 38.6979, Lon: -9.3017}},
		Feeds:      []FeedSource{{ID: "feed-1", Name: "Private RSS", URL: "https://feeds.example/private-token.xml", Enabled: true}},
		M3USources: []M3USource{{ID: "m3u-1", Name: "Private Playlist", URL: "https://iptv.example/user/password/list.m3u", Enabled: true}},
		Xtream:     []XtreamSource{{ID: "xt-1", Name: "Private Provider", BaseURL: "http://iptv.example:8080", StreamBaseURL: "https://iptv.example:8443", Username: "secret-user", Password: "secret-pass", Enabled: true, CategoriesConfigured: true, CategoryIDs: []string{"12", "34"}}},
	}
	stored, err := encodeSettingsWithExisting(settings, storedSettings{})
	if err != nil {
		t.Fatal(err)
	}
	serialized, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-token", "secret-user", "secret-pass", "/user/password/"} {
		if strings.Contains(string(serialized), secret) {
			t.Fatalf("stored document leaked %q", secret)
		}
	}
	decoded, err := decodeSettings(stored)
	if err != nil {
		t.Fatal(err)
	}
	feedURL := ""
	for _, feed := range decoded.Feeds {
		if feed.ID == "feed-1" {
			feedURL = feed.URL
			break
		}
	}
	if feedURL != settings.Feeds[0].URL || decoded.M3USources[0].URL != settings.M3USources[0].URL || decoded.Xtream[0].Password != settings.Xtream[0].Password || decoded.Xtream[0].StreamBaseURL != settings.Xtream[0].StreamBaseURL || !reflect.DeepEqual(decoded.CalendarCountries, settings.CalendarCountries) || !reflect.DeepEqual(decoded.SectionOrder, settings.SectionOrder) {
		t.Fatal("encrypted sources did not round-trip")
	}
	view := View(decoded)
	if view.Xtream[0].Configured != true || view.Xtream[0].BaseURL != settings.Xtream[0].BaseURL || view.Xtream[0].StreamBaseURL != settings.Xtream[0].StreamBaseURL || !view.Xtream[0].CategoriesConfigured || !reflect.DeepEqual(view.Xtream[0].CategoryIDs, []string{"12", "34"}) {
		t.Fatal("settings view should expose Xtream URLs and preserve category selection")
	}
	viewJSON, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(viewJSON), settings.Xtream[0].Username) || strings.Contains(string(viewJSON), settings.Xtream[0].Password) {
		t.Fatal("settings view must not return Xtream credentials")
	}
}

func TestEncodingSecretSourceRequiresEncryptionKey(t *testing.T) {
	t.Setenv("CONFIG_ENCRYPTION_KEY", "")
	_, err := encodeSettingsWithExisting(Settings{M3USources: []M3USource{{ID: "m3u", Name: "Playlist", URL: defaultM3UURL}}}, storedSettings{})
	if err == nil || !strings.Contains(err.Error(), "CONFIG_ENCRYPTION_KEY") {
		t.Fatalf("expected encryption-key configuration error, got %v", err)
	}
}
