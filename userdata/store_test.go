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
	foundBloomberg := false
	for _, feed := range settings.Feeds {
		if feed.Name == "Bloomberg" && feed.URL == "https://feeds.bloomberg.com/markets/news.rss" && feed.Enabled {
			foundBloomberg = true
		}
	}
	if !foundBloomberg {
		t.Fatal("default RSS feeds should include enabled Bloomberg markets feed")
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

func TestDefaultSettingsIncludeBloombergAlongsideConfiguredServerFeeds(t *testing.T) {
	t.Setenv("NEWS_FEEDS", `[{"name":"Hacker News","url":"https://news.ycombinator.com/rss"},{"name":"World","url":"https://example.com/world.xml"}]`)
	settings := DefaultSettings()
	if len(settings.Feeds) != 3 {
		t.Fatalf("expected configured defaults plus Bloomberg, got %d feeds: %#v", len(settings.Feeds), settings.Feeds)
	}
	if settings.Feeds[0].Name != "Hacker News" || settings.Feeds[1].Name != "World" || settings.Feeds[2].Name != "Bloomberg" || !settings.Feeds[2].Enabled {
		t.Fatalf("expected original feeds plus enabled Bloomberg, got %#v", settings.Feeds)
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
		Xtream:     []XtreamSource{{ID: "xt-1", Name: "Private Provider", BaseURL: "https://iptv.example:8443", Username: "secret-user", Password: "secret-pass", Enabled: true, CategoriesConfigured: true, CategoryIDs: []string{"12", "34"}}},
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
	if decoded.Feeds[0].URL != settings.Feeds[0].URL || decoded.M3USources[0].URL != settings.M3USources[0].URL || decoded.Xtream[0].Password != settings.Xtream[0].Password || !reflect.DeepEqual(decoded.CalendarCountries, settings.CalendarCountries) || !reflect.DeepEqual(decoded.SectionOrder, settings.SectionOrder) {
		t.Fatal("encrypted sources did not round-trip")
	}
	if view := View(decoded); view.Xtream[0].Configured != true || !view.Xtream[0].CategoriesConfigured || !reflect.DeepEqual(view.Xtream[0].CategoryIDs, []string{"12", "34"}) {
		t.Fatal("settings view should preserve category selection without returning credentials")
	}
}

func TestEncodingSecretSourceRequiresEncryptionKey(t *testing.T) {
	t.Setenv("CONFIG_ENCRYPTION_KEY", "")
	_, err := encodeSettingsWithExisting(Settings{M3USources: []M3USource{{ID: "m3u", Name: "Playlist", URL: defaultM3UURL}}}, storedSettings{})
	if err == nil || !strings.Contains(err.Error(), "CONFIG_ENCRYPTION_KEY") {
		t.Fatalf("expected encryption-key configuration error, got %v", err)
	}
}
