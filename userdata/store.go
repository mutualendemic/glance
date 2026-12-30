package userdata

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"glance/config"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const defaultM3UURL = "https://raw.githubusercontent.com/LITUATUI/M3UPT/refs/heads/main/M3U/M3UPT.m3u"

type Identity struct {
	ID      string `json:"id" bson:"id"`
	Email   string `json:"email" bson:"email"`
	Name    string `json:"name" bson:"name"`
	Picture string `json:"picture,omitempty" bson:"picture,omitempty"`
}

type FeedSource struct {
	ID      string `json:"id" bson:"id"`
	Name    string `json:"name" bson:"name"`
	URL     string `json:"url,omitempty" bson:"-"`
	Enabled bool   `json:"enabled" bson:"enabled"`
}

type M3USource struct {
	ID      string `json:"id" bson:"id"`
	Name    string `json:"name" bson:"name"`
	URL     string `json:"url,omitempty" bson:"-"`
	Enabled bool   `json:"enabled" bson:"enabled"`
}

type XtreamSource struct {
	ID                   string   `json:"id" bson:"id"`
	Name                 string   `json:"name" bson:"name"`
	BaseURL              string   `json:"baseUrl,omitempty" bson:"-"`
	StreamBaseURL        string   `json:"streamBaseUrl,omitempty" bson:"-"`
	Username             string   `json:"username,omitempty" bson:"-"`
	Password             string   `json:"password,omitempty" bson:"-"`
	Enabled              bool     `json:"enabled" bson:"enabled"`
	CategoriesConfigured bool     `json:"categoriesConfigured" bson:"categoriesConfigured"`
	CategoryIDs          []string `json:"categoryIds,omitempty" bson:"categoryIds,omitempty"`
}

type Settings struct {
	Units             string              `json:"units" bson:"units"`
	CalendarCountries []string            `json:"calendarCountries" bson:"calendarCountries"`
	CalendarCountry   string              `json:"calendarCountry,omitempty" bson:"calendarCountry,omitempty"`
	SectionOrder      []string            `json:"sectionOrder" bson:"sectionOrder"`
	TimeFormat        string              `json:"timeFormat" bson:"timeFormat"`
	Cities            []config.CityConfig `json:"cities" bson:"cities"`
	Stocks            config.StocksConfig `json:"stocks" bson:"stocks"`
	Slides            config.SlidesConfig `json:"slides" bson:"slides"`
	Feeds             []FeedSource        `json:"feeds" bson:"-"`
	M3USources        []M3USource         `json:"m3uSources" bson:"-"`
	Xtream            []XtreamSource      `json:"xtreamSources" bson:"-"`
}

type SourceStatus struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Configured bool   `json:"configured"`
}

type XtreamSourceStatus struct {
	ID                   string   `json:"id"`
	Name                 string   `json:"name"`
	Enabled              bool     `json:"enabled"`
	Configured           bool     `json:"configured"`
	BaseURL              string   `json:"baseUrl,omitempty"`
	StreamBaseURL        string   `json:"streamBaseUrl,omitempty"`
	CategoriesConfigured bool     `json:"categoriesConfigured"`
	CategoryIDs          []string `json:"categoryIds,omitempty"`
}

type SettingsView struct {
	Units             string               `json:"units"`
	CalendarCountries []string             `json:"calendarCountries"`
	CalendarCountry   string               `json:"calendarCountry,omitempty"`
	SectionOrder      []string             `json:"sectionOrder"`
	TimeFormat        string               `json:"timeFormat"`
	Cities            []config.CityConfig  `json:"cities"`
	Stocks            config.StocksConfig  `json:"stocks"`
	Slides            config.SlidesConfig  `json:"slides"`
	Feeds             []SourceStatus       `json:"feeds"`
	M3USources        []SourceStatus       `json:"m3uSources"`
	Xtream            []XtreamSourceStatus `json:"xtreamSources"`
}

type storedSource struct {
	ID                   string   `bson:"id"`
	Name                 string   `bson:"name"`
	Enabled              bool     `bson:"enabled"`
	Encrypted            string   `bson:"encrypted"`
	CategoriesConfigured bool     `bson:"categoriesConfigured,omitempty"`
	CategoryIDs          []string `bson:"categoryIds,omitempty"`
}

type storedSettings struct {
	Units             string              `bson:"units"`
	CalendarCountries []string            `bson:"calendarCountries,omitempty"`
	CalendarCountry   string              `bson:"calendarCountry,omitempty"`
	SectionOrder      []string            `bson:"sectionOrder,omitempty"`
	TimeFormat        string              `bson:"timeFormat"`
	Cities            []config.CityConfig `bson:"cities"`
	Stocks            config.StocksConfig `bson:"stocks"`
	Slides            config.SlidesConfig `bson:"slides"`
	Feeds             []storedSource      `bson:"feeds"`
	M3USources        []storedSource      `bson:"m3uSources"`
	Xtream            []storedSource      `bson:"xtreamSources"`
}

type storedUser struct {
	ID        string         `bson:"_id"`
	Identity  Identity       `bson:"identity"`
	Settings  storedSettings `bson:"settings"`
	CreatedAt time.Time      `bson:"createdAt"`
	UpdatedAt time.Time      `bson:"updatedAt"`
}

var (
	clientMu sync.Mutex
	client   *mongo.Client
)

func mongoDatabase(ctx context.Context) (*mongo.Database, error) {
	uri := strings.TrimSpace(os.Getenv("MONGODB_URI"))
	if uri == "" {
		return nil, errors.New("MONGODB_URI is not configured")
	}
	clientMu.Lock()
	defer clientMu.Unlock()
	if client == nil {
		connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		created, err := mongo.Connect(connectCtx, options.Client().ApplyURI(uri).SetServerSelectionTimeout(8*time.Second))
		if err != nil {
			return nil, fmt.Errorf("connect to user database: %w", err)
		}
		if err := created.Ping(connectCtx, nil); err != nil {
			_ = created.Disconnect(context.Background())
			return nil, fmt.Errorf("ping user database: %w", err)
		}
		client = created
	}
	database := strings.TrimSpace(os.Getenv("MONGODB_DATABASE"))
	if database == "" {
		database = "glance"
	}
	return client.Database(database), nil
}

func StorageConfigError() error {
	if strings.TrimSpace(os.Getenv("MONGODB_URI")) == "" {
		return errors.New("MONGODB_URI must be configured")
	}
	if _, err := encryptionKey(); err != nil {
		return err
	}
	return nil
}

func usersCollection(ctx context.Context) (*mongo.Collection, error) {
	database, err := mongoDatabase(ctx)
	if err != nil {
		return nil, err
	}
	return database.Collection("users"), nil
}

// DefaultSettings copies the current embedded dashboard defaults for a new account.
// Xtream sources deliberately start empty because they contain private credentials.
func DefaultSettings() Settings {
	cfg, _, _, err := config.LoadNormalizedConfig()
	if err != nil {
		cfg = config.DashboardConfig{Units: "C", TimeFormat: "24h", Calendar: config.CalendarConfig{Country: "PT"}}
	}
	feeds := defaultFeeds()
	return Settings{
		Units:             cfg.Units,
		CalendarCountries: append([]string(nil), cfg.Calendar.Countries...),
		CalendarCountry:   cfg.Calendar.Country,
		TimeFormat:        cfg.TimeFormat,
		Cities:            append([]config.CityConfig(nil), cfg.Cities...),
		Stocks:            cfg.Stocks,
		Slides:            cfg.Slides,
		Feeds:             feeds,
		M3USources:        []M3USource{{ID: "default-m3upt", Name: "M3UPT", URL: defaultM3UURL, Enabled: true}},
		Xtream:            []XtreamSource{},
	}
}

func isLegacyDefaultFeedSet(feeds []FeedSource) bool {
	if len(feeds) == 4 {
		legacyURLs := map[string]bool{
			"https://news.ycombinator.com/rss": true,
			"https://hnrss.org/frontpage":      true,
			"https://news.google.com/rss/headlines/section/geo/Portugal?hl=pt-PT&gl=PT&ceid=PT:pt": true,
			"https://news.google.com/rss/headlines/section/topic/WORLD?hl=pt-PT&gl=PT&ceid=PT:pt":  true,
			"https://feeds.bloomberg.com/markets/news.rss":                                         true,
		}
		currentURLs := map[string]bool{
			"https://krebsonsecurity.com/feed/":          true,
			"https://www.quantamagazine.org/feed/":       true,
			"https://simonwillison.net/atom/everything/": true,
			"https://www.politico.eu/feed/":              true,
		}
		legacyMatch := true
		currentMatch := true
		for _, feed := range feeds {
			url := strings.TrimSpace(feed.URL)
			if !legacyURLs[url] {
				legacyMatch = false
			}
			if !currentURLs[url] {
				currentMatch = false
			}
		}
		return legacyMatch || currentMatch
	}
	return false
}

func DefaultNewsFeeds() []FeedSource {
	feeds := defaultFeeds()
	copyFeeds := make([]FeedSource, len(feeds))
	copy(copyFeeds, feeds)
	return copyFeeds
}

func newsFeedKey(raw string) string {
	url := strings.TrimSpace(raw)
	if url == "https://news.ycombinator.com/rss" || url == "https://hnrss.org/frontpage" {
		return "hacker-news"
	}
	return url
}

func mergeDefaultNewsFeeds(saved []FeedSource) []FeedSource {
	defaults := defaultFeeds()
	savedByID := make(map[string]FeedSource, len(saved))
	for _, source := range saved {
		savedByID[source.ID] = source
	}
	merged := make([]FeedSource, 0, len(defaults)+len(saved))
	seen := make(map[string]bool, len(defaults)+len(saved))
	seenURLs := make(map[string]bool, len(defaults)+len(saved))
	for _, source := range defaults {
		if previous, ok := savedByID[source.ID]; ok {
			source.Enabled = previous.Enabled
		} else {
			key := newsFeedKey(source.URL)
			for _, savedSource := range saved {
				if newsFeedKey(savedSource.URL) == key {
					source.Enabled = savedSource.Enabled
					break
				}
			}
		}
		merged = append(merged, source)
		seen[source.ID] = true
		seenURLs[newsFeedKey(source.URL)] = true
	}
	for _, source := range saved {
		url := newsFeedKey(source.URL)
		if seen[source.ID] || seenURLs[url] {
			continue
		}
		merged = append(merged, source)
		seen[source.ID] = true
		seenURLs[url] = true
	}
	return merged
}

func defaultFeeds() []FeedSource {
	return []FeedSource{
		{ID: "default-hacker-news", Name: "Hacker News", URL: "https://hnrss.org/frontpage", Enabled: true},
		{ID: "default-google-portugal", Name: "Google News Portugal", URL: "https://news.google.com/rss/headlines/section/geo/Portugal?hl=pt-PT&gl=PT&ceid=PT:pt", Enabled: true},
		{ID: "default-google-world", Name: "Google News World", URL: "https://news.google.com/rss/headlines/section/topic/WORLD?hl=pt-PT&gl=PT&ceid=PT:pt", Enabled: true},
		{ID: "default-krebs-on-security", Name: "Krebs on Security", URL: "https://krebsonsecurity.com/feed/", Enabled: true},
		{ID: "default-quantamagazine", Name: "Quanta Magazine", URL: "https://www.quantamagazine.org/feed/", Enabled: true},
		{ID: "default-simon-willison", Name: "Simon Willison", URL: "https://simonwillison.net/atom/everything/", Enabled: true},
		{ID: "default-politico-europe", Name: "POLITICO Europe", URL: "https://www.politico.eu/feed/", Enabled: true},
		{ID: "default-bloomberg", Name: "Bloomberg", URL: "https://feeds.bloomberg.com/markets/news.rss", Enabled: true},
	}
}

func parseEnvFeeds(raw string) []FeedSource {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var input []struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if json.Unmarshal([]byte(raw), &input) == nil {
		feeds := make([]FeedSource, 0, len(input))
		for i, item := range input {
			if validHTTPURL(item.URL) {
				id := fmt.Sprintf("default-feed-%d", i+1)
				name := strings.TrimSpace(item.Name)
				if name == "" {
					name = fmt.Sprintf("Feed %d", i+1)
				}
				feeds = append(feeds, FeedSource{ID: id, Name: name, URL: strings.TrimSpace(item.URL), Enabled: true})
			}
		}
		return feeds
	}
	feeds := make([]FeedSource, 0)
	for i, line := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		u := strings.TrimSpace(line)
		if validHTTPURL(u) {
			feeds = append(feeds, FeedSource{ID: fmt.Sprintf("default-feed-%d", i+1), Name: fmt.Sprintf("Feed %d", i+1), URL: u, Enabled: true})
		}
	}
	return feeds
}

func validHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Hostname() != "" && parsed.User == nil
}

func validHTTPSURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == ""
}

func EnsureUser(ctx context.Context, identity Identity) error {
	if strings.TrimSpace(identity.ID) == "" || strings.TrimSpace(identity.Email) == "" {
		return errors.New("Google identity is missing an ID or email")
	}
	collection, err := usersCollection(ctx)
	if err != nil {
		return err
	}
	identity.ID = strings.TrimSpace(identity.ID)
	identity.Email = strings.ToLower(strings.TrimSpace(identity.Email))
	identity.Name = strings.TrimSpace(identity.Name)
	identity.Picture = strings.TrimSpace(identity.Picture)
	now := time.Now().UTC()
	defaults, err := encodeSettingsWithExisting(DefaultSettings(), storedSettings{})
	if err != nil {
		return err
	}
	_, err = collection.UpdateOne(ctx, bson.M{"_id": identity.ID}, bson.M{
		"$set":         bson.M{"identity": identity, "updatedAt": now},
		"$setOnInsert": bson.M{"settings": defaults, "createdAt": now},
	}, options.Update().SetUpsert(true))
	return err
}

func GetSettings(ctx context.Context, userID string) (Settings, error) {
	collection, err := usersCollection(ctx)
	if err != nil {
		return Settings{}, err
	}
	var document storedUser
	if err := collection.FindOne(ctx, bson.M{"_id": userID}).Decode(&document); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return DefaultSettings(), nil
		}
		return Settings{}, err
	}
	return decodeSettings(document.Settings)
}

func SaveSettings(ctx context.Context, userID string, settings Settings) error {
	collection, err := usersCollection(ctx)
	if err != nil {
		return err
	}
	var existing storedUser
	if err := collection.FindOne(ctx, bson.M{"_id": userID}).Decode(&existing); err != nil {
		return err
	}
	stored, err := encodeSettingsWithExisting(settings, existing.Settings)
	if err != nil {
		return err
	}
	_, err = collection.UpdateOne(ctx, bson.M{"_id": userID}, bson.M{"$set": bson.M{"settings": stored, "updatedAt": time.Now().UTC()}})
	return err
}

func View(settings Settings) SettingsView {
	countries := config.NormalizeCalendarCountries(settings.CalendarCountries)
	if len(countries) == 0 && settings.CalendarCountry != "" {
		countries = config.NormalizeCalendarCountries([]string{settings.CalendarCountry})
	}
	if len(countries) == 0 {
		countries = config.NormalizeCalendarCountries(DefaultSettings().CalendarCountries)
	}
	view := SettingsView{Units: settings.Units, CalendarCountries: countries, CalendarCountry: countries[0], SectionOrder: config.NormalizeDashboardSectionOrder(settings.SectionOrder), TimeFormat: settings.TimeFormat, Cities: settings.Cities, Stocks: settings.Stocks, Slides: settings.Slides}
	for _, source := range settings.Feeds {
		view.Feeds = append(view.Feeds, SourceStatus{ID: source.ID, Name: source.Name, Enabled: source.Enabled, Configured: source.URL != ""})
	}
	for _, source := range settings.M3USources {
		view.M3USources = append(view.M3USources, SourceStatus{ID: source.ID, Name: source.Name, Enabled: source.Enabled, Configured: source.URL != ""})
	}
	for _, source := range settings.Xtream {
		view.Xtream = append(view.Xtream, XtreamSourceStatus{ID: source.ID, Name: source.Name, Enabled: source.Enabled, Configured: source.BaseURL != "" && source.Username != "" && source.Password != "", BaseURL: source.BaseURL, StreamBaseURL: source.StreamBaseURL, CategoriesConfigured: source.CategoriesConfigured, CategoryIDs: append([]string(nil), source.CategoryIDs...)})
	}
	if view.Feeds == nil {
		view.Feeds = []SourceStatus{}
	}
	if view.M3USources == nil {
		view.M3USources = []SourceStatus{}
	}
	if view.Xtream == nil {
		view.Xtream = []XtreamSourceStatus{}
	}
	return view
}

func encodeSettings(settings Settings) storedSettings {
	countries := config.NormalizeCalendarCountries(settings.CalendarCountries)
	legacyCountry := settings.CalendarCountry
	if len(countries) > 0 {
		legacyCountry = countries[0]
	} else if legacyCountry != "" {
		countries = []string{legacyCountry}
	}
	return storedSettings{Units: settings.Units, CalendarCountries: countries, CalendarCountry: legacyCountry, SectionOrder: config.NormalizeDashboardSectionOrder(settings.SectionOrder), TimeFormat: settings.TimeFormat, Cities: settings.Cities, Stocks: settings.Stocks, Slides: settings.Slides}
}

func encodeSettingsWithExisting(settings Settings, existing storedSettings) (storedSettings, error) {
	key, err := encryptionKey()
	if err != nil && (len(settings.Feeds)+len(settings.M3USources)+len(settings.Xtream) > 0) {
		return storedSettings{}, err
	}
	stored := encodeSettings(settings)
	var errFeeds, errM3U, errXtream error
	stored.Feeds, errFeeds = encodeFeedSources(settings.Feeds, existing.Feeds, key)
	stored.M3USources, errM3U = encodeM3USources(settings.M3USources, existing.M3USources, key)
	stored.Xtream, errXtream = encodeXtreamSources(settings.Xtream, existing.Xtream, key)
	if errFeeds != nil {
		return storedSettings{}, errFeeds
	}
	if errM3U != nil {
		return storedSettings{}, errM3U
	}
	if errXtream != nil {
		return storedSettings{}, errXtream
	}
	return stored, nil
}

func encodeFeedSources(sources []FeedSource, existing []storedSource, key []byte) ([]storedSource, error) {
	oldByID := make(map[string]storedSource, len(existing))
	for _, source := range existing {
		oldByID[source.ID] = source
	}
	defaults := make(map[string]FeedSource)
	for _, source := range defaultFeeds() {
		defaults[source.ID] = source
	}
	normalized := append([]FeedSource(nil), sources...)
	for i := range normalized {
		source := &normalized[i]
		if !strings.HasPrefix(source.ID, "default-") {
			continue
		}
		if canonical, exists := defaults[source.ID]; exists {
			if strings.TrimSpace(source.Name) != canonical.Name {
				return nil, errors.New("default RSS feed names cannot be changed")
			}
			if source.URL == "" {
				source.URL = canonical.URL
			}
		}
		old, exists := oldByID[source.ID]
		if exists && strings.TrimSpace(source.Name) != strings.TrimSpace(old.Name) {
			return nil, errors.New("default RSS feed names cannot be changed")
		}
	}
	for id, source := range oldByID {
		if strings.HasPrefix(id, "default-") {
			found := false
			for _, submitted := range sources {
				if submitted.ID == id {
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("default RSS feed %q cannot be removed", source.Name)
			}
		}
	}
	return encodeSources(existing, key, len(normalized), func(i int) (string, string, bool, string, error) {
		source := normalized[i]
		return source.ID, source.Name, source.Enabled, source.URL, nil
	})
}

func encodeM3USources(sources []M3USource, existing []storedSource, key []byte) ([]storedSource, error) {
	return encodeSources(existing, key, len(sources), func(i int) (string, string, bool, string, error) {
		source := sources[i]
		if source.URL != "" && !validHTTPURL(source.URL) {
			return "", "", false, "", fmt.Errorf("invalid M3U URL for %q", source.Name)
		}
		return source.ID, source.Name, source.Enabled, source.URL, nil
	})
}

func encodeXtreamSources(sources []XtreamSource, existing []storedSource, key []byte) ([]storedSource, error) {
	old := make(map[string]storedSource, len(existing))
	for _, source := range existing {
		old[source.ID] = source
	}
	result := make([]storedSource, 0, len(sources))
	seen := map[string]bool{}
	for _, source := range sources {
		id := strings.TrimSpace(source.ID)
		if id == "" || seen[id] {
			return nil, errors.New("Xtream source IDs must be unique and non-empty")
		}
		seen[id] = true
		if prior, ok := old[id]; ok && (source.BaseURL == "" || source.StreamBaseURL == "" || source.Username == "" || source.Password == "") {
			secret, err := decryptSecret(key, prior.Encrypted)
			if err != nil {
				return nil, err
			}
			var parts []string
			if err := json.Unmarshal(secret, &parts); err != nil || (len(parts) != 3 && len(parts) != 4) {
				return nil, errors.New("invalid encrypted Xtream source")
			}
			if source.BaseURL == "" {
				source.BaseURL = parts[0]
			}
			if source.StreamBaseURL == "" && len(parts) == 4 {
				source.StreamBaseURL = parts[1]
			}
			if source.Username == "" {
				if len(parts) == 4 {
					source.Username = parts[2]
				} else {
					source.Username = parts[1]
				}
			}
			if source.Password == "" {
				if len(parts) == 4 {
					source.Password = parts[3]
				} else {
					source.Password = parts[2]
				}
			}
		}
		if !validHTTPURL(source.BaseURL) || strings.TrimSpace(source.Username) == "" || strings.TrimSpace(source.Password) == "" || (source.StreamBaseURL != "" && !validHTTPSURL(source.StreamBaseURL)) {
			return nil, fmt.Errorf("Xtream source %q requires a valid HTTP(S) URL, username, and password", source.Name)
		}
		secret, err := json.Marshal([]string{source.BaseURL, source.StreamBaseURL, source.Username, source.Password})
		if err != nil {
			return nil, err
		}
		sealed, err := encryptSecret(key, secret)
		if err != nil {
			return nil, err
		}
		result = append(result, storedSource{ID: id, Name: strings.TrimSpace(source.Name), Enabled: source.Enabled, Encrypted: sealed, CategoriesConfigured: source.CategoriesConfigured, CategoryIDs: append([]string(nil), source.CategoryIDs...)})
	}
	return result, nil
}

func encodeSources(existing []storedSource, key []byte, count int, get func(int) (string, string, bool, string, error)) ([]storedSource, error) {
	old := make(map[string]storedSource, len(existing))
	for _, source := range existing {
		old[source.ID] = source
	}
	result := make([]storedSource, 0, count)
	seen := map[string]bool{}
	for i := 0; i < count; i++ {
		id, name, enabled, secret, err := get(i)
		if err != nil {
			return nil, err
		}
		if secret != "" && !validHTTPURL(secret) {
			return nil, fmt.Errorf("invalid source URL for %q", name)
		}
		id, name = strings.TrimSpace(id), strings.TrimSpace(name)
		if id == "" || seen[id] {
			return nil, errors.New("source IDs must be unique and non-empty")
		}
		seen[id] = true
		sealed := ""
		if secret != "" {
			sealed, err = encryptSecret(key, []byte(secret))
			if err != nil {
				return nil, err
			}
		} else if prior, ok := old[id]; ok {
			sealed = prior.Encrypted
		} else {
			return nil, fmt.Errorf("source %q needs a URL", name)
		}
		result = append(result, storedSource{ID: id, Name: name, Enabled: enabled, Encrypted: sealed})
	}
	return result, nil
}

func decodeSettings(stored storedSettings) (Settings, error) {
	countries := config.NormalizeCalendarCountries(stored.CalendarCountries)
	if len(countries) == 0 && stored.CalendarCountry != "" {
		countries = config.NormalizeCalendarCountries([]string{stored.CalendarCountry})
	}
	if len(countries) == 0 {
		countries = config.NormalizeCalendarCountries(DefaultSettings().CalendarCountries)
	}
	settings := Settings{Units: stored.Units, CalendarCountries: countries, CalendarCountry: countries[0], SectionOrder: append([]string(nil), stored.SectionOrder...), TimeFormat: stored.TimeFormat, Cities: stored.Cities, Stocks: stored.Stocks, Slides: slidesWithDefaults(stored.Slides)}
	if len(stored.Feeds)+len(stored.M3USources)+len(stored.Xtream) == 0 {
		settings.Feeds = mergeDefaultNewsFeeds(nil)
		return settings, nil
	}
	key, err := encryptionKey()
	if err != nil {
		return Settings{}, err
	}
	for _, source := range stored.Feeds {
		secret, err := decryptSecret(key, source.Encrypted)
		if err != nil {
			return Settings{}, err
		}
		settings.Feeds = append(settings.Feeds, FeedSource{ID: source.ID, Name: source.Name, URL: string(secret), Enabled: source.Enabled})
	}
	if isLegacyDefaultFeedSet(settings.Feeds) {
		settings.Feeds = defaultFeeds()
	}
	settings.Feeds = mergeDefaultNewsFeeds(settings.Feeds)
	for _, source := range stored.M3USources {
		secret, err := decryptSecret(key, source.Encrypted)
		if err != nil {
			return Settings{}, err
		}
		settings.M3USources = append(settings.M3USources, M3USource{ID: source.ID, Name: source.Name, URL: string(secret), Enabled: source.Enabled})
	}
	for _, source := range stored.Xtream {
		secret, err := decryptSecret(key, source.Encrypted)
		if err != nil {
			return Settings{}, err
		}
		var parts []string
		if err := json.Unmarshal(secret, &parts); err != nil || (len(parts) != 3 && len(parts) != 4) {
			return Settings{}, errors.New("invalid encrypted Xtream source")
		}
		streamBaseURL, username, password := "", parts[1], parts[2]
		if len(parts) == 4 {
			streamBaseURL, username, password = parts[1], parts[2], parts[3]
		}
		settings.Xtream = append(settings.Xtream, XtreamSource{ID: source.ID, Name: source.Name, BaseURL: parts[0], StreamBaseURL: streamBaseURL, Username: username, Password: password, Enabled: source.Enabled, CategoriesConfigured: source.CategoriesConfigured, CategoryIDs: append([]string(nil), source.CategoryIDs...)})
	}
	return settings, nil
}

func slidesWithDefaults(slides config.SlidesConfig) config.SlidesConfig {
	defaults := DefaultSettings().Slides
	if slides.Weather == nil {
		slides.Weather = defaults.Weather
	}
	if slides.Stocks == nil {
		slides.Stocks = defaults.Stocks
	}
	if slides.Calendar == nil {
		slides.Calendar = defaults.Calendar
	}
	if slides.World == nil {
		slides.World = defaults.World
	}
	if slides.News == nil {
		slides.News = defaults.News
	}
	if slides.Photos == nil {
		slides.Photos = defaults.Photos
	}
	if slides.Streams == nil {
		slides.Streams = defaults.Streams
	}
	if slides.Xtream == nil {
		slides.Xtream = defaults.Xtream
	}
	return slides
}

func encryptionKey() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("CONFIG_ENCRYPTION_KEY"))
	if raw == "" {
		return nil, errors.New("CONFIG_ENCRYPTION_KEY must be configured before saving source URLs or credentials")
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
	return nil, errors.New("CONFIG_ENCRYPTION_KEY must be a 32-byte key encoded as hex or base64")
}

func encryptSecret(key, plaintext []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plaintext, []byte("glance-user-config-v1"))
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

func decryptSecret(key []byte, encoded string) ([]byte, error) {
	sealed, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize() {
		return nil, errors.New("encrypted source is truncated")
	}
	nonce, ciphertext := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ciphertext, []byte("glance-user-config-v1"))
}
