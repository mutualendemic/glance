package config

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
)

//go:embed dashboard.config.json
var embeddedConfigJSON []byte

var (
	embeddedOnce    sync.Once
	embeddedCfg     DashboardConfig
	embeddedVersion string
	embeddedErr     error
)

type NightModeConfig struct {
	Enabled    bool    `json:"enabled"`
	StartHour  int     `json:"startHour"`
	EndHour    int     `json:"endHour"`
	DimOpacity float64 `json:"dimOpacity"`
}

// AmbientConfig controls the night ambient screen (large clock, weather, time
// to sunrise), shown during nightMode hours. A tap wakes the dashboards; after
// ResumeAfterSeconds without activity the ambient screen returns.
type AmbientConfig struct {
	Enabled            *bool `json:"enabled"` // default true when omitted
	ResumeAfterSeconds int   `json:"resumeAfterSeconds"`
}

type RefreshConfig struct {
	PollMinutes     int `json:"pollMinutes"`
	DailyReloadHour int `json:"dailyReloadHour"`
}

type SlidesConfig struct {
	Weather  *bool `json:"weather"`
	Stocks   *bool `json:"stocks"`
	Calendar *bool `json:"calendar"`
	World    *bool `json:"world"`
	News     *bool `json:"news"`
	Photos   *bool `json:"photos"`
	Streams  *bool `json:"streams"`
	Xtream   *bool `json:"xtream"`
}

type CarouselScheduleStep struct {
	Slide   string `json:"slide"`
	Seconds int    `json:"seconds"`
}

type CarouselConfig struct {
	AutoRotate         bool                   `json:"autoRotate"`
	IntervalSeconds    int                    `json:"intervalSeconds"`
	ManualPauseSeconds int                    `json:"manualPauseSeconds"`
	Schedule           []CarouselScheduleStep `json:"schedule,omitempty"`
	SectionOrder       []string               `json:"sectionOrder,omitempty"`
}

type HolidayThemeConfig struct {
	Enabled *bool  `json:"enabled"`
	Start   string `json:"start,omitempty"`
	End     string `json:"end,omitempty"`
}

type PhotosConfig struct {
	SlideIntervalSeconds int                           `json:"slideIntervalSeconds"`
	HolidayThemes        map[string]HolidayThemeConfig `json:"holidayThemes,omitempty"`
}

type CalendarConfig struct {
	Countries            []string `json:"countries,omitempty"`
	Country              string   `json:"country,omitempty"` // Legacy single-country setting
	TripCountdownDays    int      `json:"tripCountdownDays"`
	HolidayCountdownDays int      `json:"holidayCountdownDays"`
}

var supportedCalendarCountries = map[string]bool{
	"PT": true, "US": true, "GB": true, "ES": true, "FR": true, "DE": true, "IT": true,
	"NL": true, "IE": true, "CA": true, "AU": true, "BR": true, "JP": true, "IN": true, "CN": true,
	"MX": true, "NZ": true, "ZA": true, "CH": true, "BE": true, "AT": true, "DK": true,
	"SE": true, "NO": true, "FI": true, "PL": true, "GR": true, "TR": true, "UA": true,
}

func IsSupportedCalendarCountry(country string) bool {
	return supportedCalendarCountries[strings.ToUpper(strings.TrimSpace(country))]
}

var defaultDashboardSectionOrder = []string{"weather", "stocks", "calendar", "world", "news", "photos", "streams", "xtream"}

func IsSupportedDashboardSection(section string) bool {
	switch strings.ToLower(strings.TrimSpace(section)) {
	case "weather", "stocks", "calendar", "world", "news", "photos", "streams", "xtream":
		return true
	default:
		return false
	}
}

func NormalizeDashboardSectionOrder(order []string) []string {
	seen := make(map[string]bool, len(order))
	result := make([]string, 0, len(defaultDashboardSectionOrder))
	for _, section := range order {
		section = strings.ToLower(strings.TrimSpace(section))
		if !IsSupportedDashboardSection(section) || seen[section] {
			continue
		}
		seen[section] = true
		result = append(result, section)
	}
	for _, section := range defaultDashboardSectionOrder {
		if !seen[section] {
			result = append(result, section)
		}
	}
	return result
}

func NormalizeCalendarCountries(countries []string) []string {
	seen := make(map[string]bool, len(countries))
	result := make([]string, 0, len(countries))
	for _, country := range countries {
		country = strings.ToUpper(strings.TrimSpace(country))
		if country == "" || !IsSupportedCalendarCountry(country) || seen[country] {
			continue
		}
		seen[country] = true
		result = append(result, country)
	}
	return result
}

type FXPairConfig struct {
	Symbol string `json:"symbol"`
	Base   string `json:"base"`
	Quote  string `json:"quote"`
	Label  string `json:"label"`
}

type WorldConfig struct {
	// HomeCurrency is the base ISO 4217 currency code (e.g. "USD"). Defaults to
	// the Home city's timezone currency or "USD" when omitted.
	HomeCurrency string `json:"homeCurrency,omitempty"`
	// Currencies is the ordered list of target ISO 4217 currency codes to display
	// against HomeCurrency (e.g. ["EUR", "CNY", "JPY", "GBP", "SGD", "AUD"]).
	Currencies []string `json:"currencies,omitempty"`
	// FXPairs is populated from Currencies/HomeCurrency (or explicitly overridden).
	FXPairs []FXPairConfig `json:"fxPairs"`
}

type CityConfig struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Region   string  `json:"region"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Timezone string  `json:"timezone"`
}

type StockSymbolConfig struct {
	Symbol string `json:"symbol"`
	Label  string `json:"label"`
	Name   string `json:"name"`
	Format string `json:"format"` // "currency" | "points" | "yield"
}

type StocksConfig struct {
	DefaultRange string              `json:"defaultRange"`
	Symbols      []StockSymbolConfig `json:"symbols"`
}

type DashboardConfig struct {
	Units            string          `json:"units"`
	TimeFormat       string          `json:"timeFormat"`
	IdleResetSeconds int             `json:"idleResetSeconds"`
	NightMode        NightModeConfig `json:"nightMode"`
	Ambient          AmbientConfig   `json:"ambient"`
	Refresh          RefreshConfig   `json:"refresh"`
	Slides           SlidesConfig    `json:"slides"`
	Carousel         CarouselConfig  `json:"carousel"`
	Calendar         CalendarConfig  `json:"calendar"`
	Photos           PhotosConfig    `json:"photos"`
	World            WorldConfig     `json:"world"`
	Cities           []CityConfig    `json:"cities"`
	Stocks           StocksConfig    `json:"stocks"`
}

// LoadNormalizedConfig returns the normalized dashboard config and version hash,
// caching the immutable embedded production config while hot-reloading disk dev configs.
func LoadNormalizedConfig() (DashboardConfig, string, bool, error) {
	if devPath := strings.TrimSpace(os.Getenv("GLANCE_DEV_CONFIG_PATH")); devPath != "" {
		raw, err := os.ReadFile(devPath)
		if err != nil {
			return DashboardConfig{}, "", true, err
		}
		cfg, err := ParseAndNormalizeConfig(raw)
		if err != nil {
			return DashboardConfig{}, "", true, err
		}
		return cfg, ComputeVersion(raw), true, nil
	}
	embeddedOnce.Do(func() {
		embeddedCfg, embeddedErr = ParseAndNormalizeConfig(embeddedConfigJSON)
		if embeddedErr == nil {
			embeddedVersion = ComputeVersion(embeddedConfigJSON)
		}
	})
	return embeddedCfg, embeddedVersion, false, embeddedErr
}

func ParseAndNormalizeConfig(raw []byte) (DashboardConfig, error) {
	var cfg DashboardConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, err
	}
	if len(cfg.Cities) == 0 {
		return cfg, fmt.Errorf("config must contain at least one city")
	}

	upperUnits := strings.ToUpper(strings.TrimSpace(cfg.Units))
	if upperUnits != "C" && upperUnits != "F" {
		upperUnits = "F"
	}
	cfg.Units = upperUnits

	if cfg.TimeFormat != "24h" {
		cfg.TimeFormat = "12h"
	}
	if cfg.IdleResetSeconds < 5 {
		cfg.IdleResetSeconds = 60
	}
	if cfg.Refresh.PollMinutes < 1 {
		cfg.Refresh.PollMinutes = 10
	}
	if cfg.Carousel.IntervalSeconds < 5 {
		cfg.Carousel.IntervalSeconds = 15
	}
	if cfg.Carousel.ManualPauseSeconds < 0 {
		cfg.Carousel.ManualPauseSeconds = 300
	}
	cfg.Carousel.Schedule = normalizeCarouselSchedule(cfg.Carousel.Schedule, cfg.Carousel.IntervalSeconds)
	if len(cfg.Carousel.SectionOrder) > 0 {
		cfg.Carousel.SectionOrder = NormalizeDashboardSectionOrder(cfg.Carousel.SectionOrder)
	}
	if cfg.Photos.SlideIntervalSeconds < 3 {
		cfg.Photos.SlideIntervalSeconds = 15
	}
	if len(cfg.Photos.HolidayThemes) > 0 {
		normalizedThemes := make(map[string]HolidayThemeConfig, len(cfg.Photos.HolidayThemes))
		for rawID, theme := range cfg.Photos.HolidayThemes {
			id := strings.ToLower(strings.TrimSpace(rawID))
			if id == "" {
				continue
			}
			enabled := true
			if theme.Enabled != nil {
				enabled = *theme.Enabled
			}
			normalizedThemes[id] = HolidayThemeConfig{
				Enabled: &enabled,
				Start:   strings.TrimSpace(theme.Start),
				End:     strings.TrimSpace(theme.End),
			}
		}
		cfg.Photos.HolidayThemes = normalizedThemes
	}
	cfg.World.HomeCurrency = strings.ToUpper(strings.TrimSpace(cfg.World.HomeCurrency))
	cfg.World.FXPairs = normalizeFXPairs(cfg.World, cfg.Cities)
	if cfg.Ambient.Enabled == nil {
		enabled := true
		cfg.Ambient.Enabled = &enabled
	}
	if cfg.Ambient.ResumeAfterSeconds < 10 {
		cfg.Ambient.ResumeAfterSeconds = 60
	}
	if cfg.NightMode.DimOpacity <= 0 || cfg.NightMode.DimOpacity > 0.9 {
		cfg.NightMode.DimOpacity = 0.55
	}
	countries := cfg.Calendar.Countries
	if len(countries) == 0 && strings.TrimSpace(cfg.Calendar.Country) != "" {
		countries = []string{cfg.Calendar.Country}
	}
	cfg.Calendar.Countries = NormalizeCalendarCountries(countries)
	if len(cfg.Calendar.Countries) == 0 {
		cfg.Calendar.Countries = []string{"PT"}
	}
	cfg.Calendar.Country = cfg.Calendar.Countries[0]
	if cfg.Calendar.TripCountdownDays <= 0 {
		cfg.Calendar.TripCountdownDays = 90
	}
	if cfg.Calendar.HolidayCountdownDays <= 0 {
		cfg.Calendar.HolidayCountdownDays = 28
	}
	defaultTrue := func(b *bool) *bool {
		if b != nil {
			return b
		}
		v := true
		return &v
	}
	cfg.Slides.Weather = defaultTrue(cfg.Slides.Weather)
	cfg.Slides.Stocks = defaultTrue(cfg.Slides.Stocks)
	cfg.Slides.Calendar = defaultTrue(cfg.Slides.Calendar)
	cfg.Slides.World = defaultTrue(cfg.Slides.World)
	cfg.Slides.News = defaultTrue(cfg.Slides.News)
	cfg.Slides.Photos = defaultTrue(cfg.Slides.Photos)
	cfg.Slides.Streams = defaultTrue(cfg.Slides.Streams)
	cfg.Slides.Xtream = defaultTrue(cfg.Slides.Xtream)
	if !*cfg.Slides.Weather && !*cfg.Slides.Stocks && !*cfg.Slides.Calendar &&
		!*cfg.Slides.World && !*cfg.Slides.News && !*cfg.Slides.Photos && !*cfg.Slides.Streams && !*cfg.Slides.Xtream {
		v := true
		cfg.Slides.Weather = &v
	}
	if strings.TrimSpace(cfg.Stocks.DefaultRange) == "" {
		cfg.Stocks.DefaultRange = "1d"
	}
	for i := range cfg.Stocks.Symbols {
		if strings.TrimSpace(cfg.Stocks.Symbols[i].Label) == "" {
			cfg.Stocks.Symbols[i].Label = cfg.Stocks.Symbols[i].Symbol
		}
		if cfg.Stocks.Symbols[i].Format == "" {
			cfg.Stocks.Symbols[i].Format = "currency"
		}
	}
	return cfg, nil
}

func normalizeCarouselSchedule(raw []CarouselScheduleStep, fallbackSeconds int) []CarouselScheduleStep {
	normalized := make([]CarouselScheduleStep, 0, len(raw))
	for _, step := range raw {
		slide := normalizeCarouselSlideName(step.Slide)
		if slide == "" {
			continue
		}
		sec := step.Seconds
		if sec < 5 {
			sec = fallbackSeconds
		}
		normalized = append(normalized, CarouselScheduleStep{
			Slide:   slide,
			Seconds: sec,
		})
	}
	if len(normalized) == 0 {
		return []CarouselScheduleStep{
			{Slide: "photos", Seconds: 60},
			{Slide: "weather", Seconds: 15},
			{Slide: "photos", Seconds: 60},
			{Slide: "stocks", Seconds: 15},
			{Slide: "photos", Seconds: 60},
			{Slide: "calendar", Seconds: 15},
			{Slide: "photos", Seconds: 60},
			{Slide: "world", Seconds: 15},
			{Slide: "photos", Seconds: 60},
			{Slide: "news", Seconds: 30},
			{Slide: "streams", Seconds: 180},
			{Slide: "xtream", Seconds: 180},
		}
	}
	return normalized
}

func normalizeCarouselSlideName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "weather":
		return "weather"
	case "stock", "stocks":
		return "stocks"
	case "calendar":
		return "calendar"
	case "photo", "photos":
		return "photos"
	case "world", "map":
		return "world"
	case "news", "headlines":
		return "news"
	case "stream", "streams", "live", "tv":
		return "streams"
	case "xtream", "xcodes":
		return "xtream"
	default:
		return ""
	}
}

// normalizeFXPairs builds FX pairs from explicit fxPairs, or from
// world.homeCurrency + world.currencies, falling back to city-derived pairs.
func normalizeFXPairs(world WorldConfig, cities []CityConfig) []FXPairConfig {
	out := make([]FXPairConfig, 0, len(world.FXPairs))
	for _, p := range world.FXPairs {
		sym := strings.TrimSpace(p.Symbol)
		if sym == "" {
			continue
		}
		base := strings.ToUpper(strings.TrimSpace(p.Base))
		quote := strings.ToUpper(strings.TrimSpace(p.Quote))
		label := strings.TrimSpace(p.Label)
		if base == "" {
			base = "USD"
		}
		if quote == "" {
			quote = strings.TrimSuffix(strings.ToUpper(sym), "=X")
		}
		if label == "" {
			label = base + " / " + quote
		}
		out = append(out, FXPairConfig{
			Symbol: sym,
			Base:   base,
			Quote:  quote,
			Label:  label,
		})
	}
	if len(out) > 0 {
		return out
	}

	if len(world.Currencies) > 0 {
		base := strings.ToUpper(strings.TrimSpace(world.HomeCurrency))
		if base == "" && len(cities) > 0 {
			base = CurrencyForTimezone(cities[0].Timezone)
		}
		if base == "" {
			base = "USD"
		}
		seen := map[string]bool{base: true}
		pairs := make([]FXPairConfig, 0, len(world.Currencies))
		for _, rawCur := range world.Currencies {
			quote := strings.ToUpper(strings.TrimSpace(rawCur))
			if quote == "" || seen[quote] {
				continue
			}
			seen[quote] = true
			symbol := quote + "=X"
			if base != "USD" {
				symbol = base + quote + "=X"
			}
			pairs = append(pairs, FXPairConfig{
				Symbol: symbol,
				Base:   base,
				Quote:  quote,
				Label:  base + " / " + quote,
			})
		}
		if len(pairs) > 0 {
			return pairs
		}
	}

	return deriveFXPairs(cities)
}

func ComputeVersion(rawConfig []byte) string {
	h := sha256.New()
	h.Write(rawConfig)
	if sha := os.Getenv("VERCEL_GIT_COMMIT_SHA"); sha != "" {
		h.Write([]byte("|"))
		h.Write([]byte(sha))
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}
