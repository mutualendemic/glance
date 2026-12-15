package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"glance/auth"
	"glance/config"
)

var (
	openMeteoBaseURL  = "https://api.open-meteo.com/v1/forecast"
	openMeteoAirURL   = "https://air-quality-api.open-meteo.com/v1/air-quality"
	weatherHTTPClient = &http.Client{Timeout: 12 * time.Second}

	weatherCacheMu sync.Mutex
	weatherCache   weatherCacheEntry
)

const weatherCacheTTL = 5 * time.Minute

type weatherCacheEntry struct {
	key       string
	weather   []CityWeather
	fetchedAt time.Time
}

type TideEvent struct {
	Time    string  `json:"time"`
	Type    string  `json:"type"`
	HeightM float64 `json:"heightM"`
}

type HourlyForecast struct {
	Time        string  `json:"time"`
	TempC       float64 `json:"tempC"`
	WeatherCode int     `json:"weatherCode"`
	PrecipProb  int     `json:"precipProb"`
	IsDay       bool    `json:"isDay"`
}

type DailyForecast struct {
	Date          string  `json:"date"`
	WeatherCode   int     `json:"weatherCode"`
	HighC         float64 `json:"highC"`
	LowC          float64 `json:"lowC"`
	PrecipProbMax int     `json:"precipProbMax"`
	PrecipSumMm   float64 `json:"precipSumMm,omitempty"`
	UVIndexMax    float64 `json:"uvIndexMax"`
}

type CityWeather struct {
	CityID              string           `json:"cityId"`
	UTCOffsetSeconds    int              `json:"utcOffsetSeconds"`
	TempC               float64          `json:"tempC"`
	FeelsLikeC          float64          `json:"feelsLikeC"`
	DewPointC           float64          `json:"dewPointC"`
	Humidity            int              `json:"humidity"`
	WindKmh             float64          `json:"windKmh"`
	VisibilityM         float64          `json:"visibilityM"`
	WeatherCode         int              `json:"weatherCode"`
	IsDay               bool             `json:"isDay"`
	CloudCover          int              `json:"cloudCover"`
	HighC               float64          `json:"highC"`
	LowC                float64          `json:"lowC"`
	Sunrise             string           `json:"sunrise"`
	Sunset              string           `json:"sunset"`
	PrecipSumMm         float64          `json:"precipSumMm"`
	SunshineSeconds     float64          `json:"sunshineSeconds"`
	TempDeltaYesterdayC *float64         `json:"tempDeltaYesterdayC"`
	RainNowcast         string           `json:"rainNowcast,omitempty"`
	WaveHeightM         *float64         `json:"waveHeightM,omitempty"`
	USAqi               *int             `json:"usAqi"`
	PM25                *float64         `json:"pm25"`
	UVIndex             *float64         `json:"uvIndex"`
	Hourly              []HourlyForecast `json:"hourly"`
	Daily               []DailyForecast  `json:"daily"`
	Tides               []TideEvent      `json:"tides,omitempty"`
}

type WeatherResponse struct {
	Version   string                 `json:"version"`
	FetchedAt string                 `json:"fetchedAt"`
	Config    config.DashboardConfig `json:"config"`
	Weather   []CityWeather          `json:"weather"`
}

// Open-Meteo Forecast raw response structures.
type omLocation struct {
	UTCOffsetSeconds int          `json:"utc_offset_seconds"`
	Current          omCurrent    `json:"current"`
	Minutely15       omMinutely15 `json:"minutely_15"`
	Hourly           omHourly     `json:"hourly"`
	Daily            omDaily      `json:"daily"`
}

type omCurrent struct {
	Time                string  `json:"time"`
	Temperature2m       float64 `json:"temperature_2m"`
	ApparentTemperature float64 `json:"apparent_temperature"`
	DewPoint2m          float64 `json:"dew_point_2m"`
	RelativeHumidity2m  int     `json:"relative_humidity_2m"`
	WeatherCode         int     `json:"weather_code"`
	WindSpeed10m        float64 `json:"wind_speed_10m"`
	Visibility          float64 `json:"visibility"`
	IsDay               int     `json:"is_day"`
	CloudCover          int     `json:"cloud_cover"`
}

type omMinutely15 struct {
	Time          []string  `json:"time"`
	Precipitation []float64 `json:"precipitation"`
}

type omHourly struct {
	Time                     []string  `json:"time"`
	Temperature2m            []float64 `json:"temperature_2m"`
	WeatherCode              []int     `json:"weather_code"`
	PrecipitationProbability []int     `json:"precipitation_probability"`
	IsDay                    []int     `json:"is_day"`
}

type omDaily struct {
	Time                        []string  `json:"time"`
	WeatherCode                 []int     `json:"weather_code"`
	Temperature2mMax            []float64 `json:"temperature_2m_max"`
	Temperature2mMin            []float64 `json:"temperature_2m_min"`
	PrecipitationProbabilityMax []int     `json:"precipitation_probability_max"`
	PrecipitationSum            []float64 `json:"precipitation_sum"`
	SunshineDuration            []float64 `json:"sunshine_duration"`
	UVIndexMax                  []float64 `json:"uv_index_max"`
	Sunrise                     []string  `json:"sunrise"`
	Sunset                      []string  `json:"sunset"`
}

// Open-Meteo Air Quality raw response structures.
type omAirLocation struct {
	Current omAirCurrent `json:"current"`
}

type omAirCurrent struct {
	USAqi   *int     `json:"us_aqi"`
	PM25    *float64 `json:"pm2_5"`
	UVIndex *float64 `json:"uv_index"`
}

// WeatherHandler serves GET /api/weather on Vercel (and locally via cmd/devserver).
func WeatherHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !auth.RequireDashboardAccess(w, r) {
		return
	}

	cfg, version, isDevDisk, err := config.LoadNormalizedConfig()
	if err != nil {
		auth.WriteJSONError(w, http.StatusInternalServerError, fmt.Sprintf("invalid dashboard config: %v", err))
		return
	}
	settings, hasUserSettings, err := settingsForRequest(r)
	if err != nil {
		auth.WriteJSONError(w, http.StatusServiceUnavailable, "Unable to load your dashboard settings")
		return
	}
	if hasUserSettings {
		cfg = applyUserSettings(cfg, settings)
		personalized, _ := json.Marshal(cfg)
		version = config.ComputeVersion(personalized)
	}

	forceRefresh := r.URL.Query().Get("refresh") == "1"
	var (
		weather    []CityWeather
		tides      map[string]MarineConditions
		weatherErr error
		wg         sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		weather, weatherErr = fetchAllWeatherCached(cfg.Cities, forceRefresh)
	}()
	go func() {
		defer wg.Done()
		tides = fetchAllTidesCached(cfg.Cities, forceRefresh)
	}()
	wg.Wait()
	if weatherErr != nil {
		auth.WriteJSONError(w, http.StatusBadGateway, fmt.Sprintf("failed to fetch weather: %v", weatherErr))
		return
	}
	for i := range weather {
		if marine, ok := tides[weather[i].CityID]; ok {
			weather[i].Tides = marine.Tides
			weather[i].WaveHeightM = marine.WaveHeightM
		}
	}

	resp := WeatherResponse{
		Version:   version,
		FetchedAt: time.Now().UTC().Format(time.RFC3339),
		Config:    cfg,
		Weather:   weather,
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if isDevDisk || auth.IsRequired() {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "public, s-maxage=600, stale-while-revalidate=300")
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func weatherCacheKey(cities []config.CityConfig) string {
	parts := make([]string, len(cities))
	for i, c := range cities {
		parts[i] = fmt.Sprintf("%s:%.4f,%.4f", c.ID, c.Lat, c.Lon)
	}
	return strings.Join(parts, "|")
}

func fetchAllWeatherCached(cities []config.CityConfig, forceRefresh bool) ([]CityWeather, error) {
	key := weatherCacheKey(cities)
	if !forceRefresh {
		weatherCacheMu.Lock()
		if weatherCache.key == key && len(weatherCache.weather) == len(cities) && time.Since(weatherCache.fetchedAt) < weatherCacheTTL {
			out := make([]CityWeather, len(weatherCache.weather))
			copy(out, weatherCache.weather)
			weatherCacheMu.Unlock()
			return out, nil
		}
		weatherCacheMu.Unlock()
	}

	fresh, err := fetchAllWeather(cities)
	if err == nil {
		weatherCacheMu.Lock()
		cachedCopy := make([]CityWeather, len(fresh))
		copy(cachedCopy, fresh)
		weatherCache = weatherCacheEntry{
			key:       key,
			weather:   cachedCopy,
			fetchedAt: time.Now(),
		}
		weatherCacheMu.Unlock()
		return fresh, nil
	}

	weatherCacheMu.Lock()
	if weatherCache.key == key && len(weatherCache.weather) == len(cities) {
		stale := make([]CityWeather, len(weatherCache.weather))
		copy(stale, weatherCache.weather)
		weatherCacheMu.Unlock()
		log.Printf("[weather] serving stale cache after upstream error: %v", err)
		return stale, nil
	}
	weatherCacheMu.Unlock()
	return nil, err
}

func fetchAllWeather(cities []config.CityConfig) ([]CityWeather, error) {
	lats := make([]string, len(cities))
	lons := make([]string, len(cities))
	for i, c := range cities {
		lats[i] = strconv.FormatFloat(c.Lat, 'f', 4, 64)
		lons[i] = strconv.FormatFloat(c.Lon, 'f', 4, 64)
	}
	latCSV := strings.Join(lats, ",")
	lonCSV := strings.Join(lons, ",")

	var (
		locations  []omLocation
		airList    []omAirLocation
		weatherErr error
		wg         sync.WaitGroup
	)

	wg.Add(2)

	// 1. Forecast + yesterday comparison (past_days=1) + 15-min rain nowcast + 5-day daily
	go func() {
		defer wg.Done()
		params := url.Values{}
		params.Set("latitude", latCSV)
		params.Set("longitude", lonCSV)
		params.Set("timezone", "auto")
		params.Set("current", "temperature_2m,apparent_temperature,dew_point_2m,relative_humidity_2m,weather_code,wind_speed_10m,visibility,is_day,cloud_cover")
		params.Set("minutely_15", "precipitation")
		params.Set("hourly", "temperature_2m,weather_code,precipitation_probability,is_day")
		params.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,precipitation_sum,sunshine_duration,uv_index_max,sunrise,sunset")
		params.Set("past_days", "1")
		params.Set("forecast_days", "5")
		params.Set("temperature_unit", "celsius")
		params.Set("wind_speed_unit", "kmh")

		body, err := weatherHTTPGet(openMeteoBaseURL + "?" + params.Encode())
		if err != nil {
			log.Printf("[weather/forecast] open-meteo fetch failed: %v", err)
			weatherErr = err
			return
		}
		locations, weatherErr = decodeOpenMeteoSlice[omLocation](body)
		if weatherErr != nil {
			log.Printf("[weather/forecast] open-meteo decode failed: %v", weatherErr)
		}
	}()

	// 2. Air Quality + PM2.5 + live UV (best-effort; degrades gracefully if unavailable)
	go func() {
		defer wg.Done()
		params := url.Values{}
		params.Set("latitude", latCSV)
		params.Set("longitude", lonCSV)
		params.Set("timezone", "auto")
		params.Set("current", "us_aqi,pm2_5,uv_index")

		body, err := weatherHTTPGet(openMeteoAirURL + "?" + params.Encode())
		if err != nil {
			log.Printf("[weather/air] open-meteo air quality fetch failed: %v", err)
			return
		}
		decoded, err := decodeOpenMeteoSlice[omAirLocation](body)
		if err != nil {
			log.Printf("[weather/air] open-meteo air quality decode failed: %v", err)
			return
		}
		airList = decoded
	}()

	wg.Wait()

	if weatherErr != nil {
		return nil, weatherErr
	}
	if len(locations) != len(cities) {
		return nil, fmt.Errorf("expected %d weather entries, got %d", len(cities), len(locations))
	}

	result := make([]CityWeather, len(cities))
	for i, loc := range locations {
		var air *omAirLocation
		if i < len(airList) {
			air = &airList[i]
		}
		result[i] = mapLocationWeather(cities[i].ID, loc, air)
	}
	return result, nil
}

func weatherHTTPGet(reqURL string) ([]byte, error) {
	resp, err := weatherHTTPClient.Get(reqURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("upstream returned status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
}

// decodeOpenMeteoSlice handles both single-location JSON objects and
// multi-location JSON arrays returned by Open-Meteo.
func decodeOpenMeteoSlice[T any](body []byte) ([]T, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty response body")
	}
	if trimmed[0] == '[' {
		var list []T
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var single T
	if err := json.Unmarshal(trimmed, &single); err != nil {
		return nil, err
	}
	return []T{single}, nil
}

func mapLocationWeather(cityID string, loc omLocation, air *omAirLocation) CityWeather {
	todayIdx := findTodayDailyIndex(loc.Current.Time, loc.Daily.Time)

	var highC, lowC, precipSumMm, sunshineSeconds float64
	if todayIdx < len(loc.Daily.Temperature2mMax) {
		highC = loc.Daily.Temperature2mMax[todayIdx]
	}
	if todayIdx < len(loc.Daily.Temperature2mMin) {
		lowC = loc.Daily.Temperature2mMin[todayIdx]
	}
	if todayIdx < len(loc.Daily.PrecipitationSum) {
		precipSumMm = loc.Daily.PrecipitationSum[todayIdx]
	}
	if todayIdx < len(loc.Daily.SunshineDuration) {
		sunshineSeconds = loc.Daily.SunshineDuration[todayIdx]
	}

	sunrise := "06:30"
	if todayIdx < len(loc.Daily.Sunrise) {
		sunrise = extractClockHHMM(loc.Daily.Sunrise[todayIdx], sunrise)
	}
	sunset := "18:30"
	if todayIdx < len(loc.Daily.Sunset) {
		sunset = extractClockHHMM(loc.Daily.Sunset[todayIdx], sunset)
	}

	var usAqi *int
	var pm25 *float64
	var uvIndex *float64
	if air != nil {
		usAqi = air.Current.USAqi
		pm25 = air.Current.PM25
		uvIndex = air.Current.UVIndex
	}

	return CityWeather{
		CityID:              cityID,
		UTCOffsetSeconds:    loc.UTCOffsetSeconds,
		TempC:               loc.Current.Temperature2m,
		FeelsLikeC:          loc.Current.ApparentTemperature,
		DewPointC:           loc.Current.DewPoint2m,
		Humidity:            loc.Current.RelativeHumidity2m,
		WindKmh:             loc.Current.WindSpeed10m,
		VisibilityM:         loc.Current.Visibility,
		WeatherCode:         loc.Current.WeatherCode,
		IsDay:               loc.Current.IsDay == 1,
		CloudCover:          loc.Current.CloudCover,
		HighC:               highC,
		LowC:                lowC,
		Sunrise:             sunrise,
		Sunset:              sunset,
		PrecipSumMm:         precipSumMm,
		SunshineSeconds:     sunshineSeconds,
		TempDeltaYesterdayC: computeTempDeltaYesterday(loc.Current.Time, loc.Current.Temperature2m, loc.Hourly, loc.Daily, todayIdx),
		RainNowcast:         computeRainNowcast(loc.Current.Time, loc.Minutely15),
		USAqi:               usAqi,
		PM25:                pm25,
		UVIndex:             uvIndex,
		Hourly:              extractNextHours(loc.Current.Time, loc.Hourly, 24),
		Daily:               extractDailyForecast(loc.Daily, todayIdx, 5),
	}
}

func findTodayDailyIndex(currentISO string, dailyTimes []string) int {
	if len(dailyTimes) == 0 {
		return 0
	}
	if len(currentISO) >= 10 {
		todayDate := currentISO[:10]
		for i, d := range dailyTimes {
			if d == todayDate {
				return i
			}
		}
	}
	if len(dailyTimes) > 5 {
		return 1
	}
	return 0
}

func computeTempDeltaYesterday(
	currentISO string,
	currentTempC float64,
	hourly omHourly,
	daily omDaily,
	todayIdx int,
) *float64 {
	if len(currentISO) >= 13 && len(hourly.Time) >= 25 && len(hourly.Temperature2m) == len(hourly.Time) {
		currentHourPrefix := currentISO[:13] + ":00"
		for i, t := range hourly.Time {
			if t == currentHourPrefix && i >= 24 {
				delta := currentTempC - hourly.Temperature2m[i-24]
				return &delta
			}
		}
	}
	if todayIdx >= 1 && todayIdx < len(daily.Temperature2mMax) {
		delta := daily.Temperature2mMax[todayIdx] - daily.Temperature2mMax[todayIdx-1]
		return &delta
	}
	return nil
}

func computeRainNowcast(currentISO string, m15 omMinutely15) string {
	n := len(m15.Time)
	if n == 0 || len(m15.Precipitation) < n || len(currentISO) < 16 {
		return ""
	}

	startIdx := -1
	for i, t := range m15.Time {
		if t >= currentISO[:16] {
			startIdx = i
			break
		}
	}
	if startIdx < 0 {
		return ""
	}

	const rainThresholdMm = 0.05
	maxSlots := 8 // 2 hours
	if startIdx+maxSlots > n {
		maxSlots = n - startIdx
	}
	if maxSlots < 2 {
		return ""
	}

	rainingNow := m15.Precipitation[startIdx] >= rainThresholdMm
	for offset := 1; offset < maxSlots; offset++ {
		isWet := m15.Precipitation[startIdx+offset] >= rainThresholdMm
		if !rainingNow && isWet {
			return fmt.Sprintf("Rain in ~%d min", offset*15)
		}
		if rainingNow && !isWet {
			return fmt.Sprintf("Rain ending in ~%d min", offset*15)
		}
	}
	return ""
}

func extractClockHHMM(iso string, fallback string) string {
	idx := strings.IndexByte(iso, 'T')
	if idx == -1 || idx+6 > len(iso) {
		return fallback
	}
	return iso[idx+1 : idx+6]
}

func extractDailyForecast(daily omDaily, startIdx int, limit int) []DailyForecast {
	n := len(daily.Time)
	if n == 0 || limit <= 0 || startIdx >= n {
		return []DailyForecast{}
	}
	end := startIdx + limit
	if end > n {
		end = n
	}
	out := make([]DailyForecast, 0, end-startIdx)
	for i := startIdx; i < end; i++ {
		var code int
		if i < len(daily.WeatherCode) {
			code = daily.WeatherCode[i]
		}
		var highC, lowC float64
		if i < len(daily.Temperature2mMax) {
			highC = daily.Temperature2mMax[i]
		}
		if i < len(daily.Temperature2mMin) {
			lowC = daily.Temperature2mMin[i]
		}
		var precip int
		if i < len(daily.PrecipitationProbabilityMax) {
			precip = daily.PrecipitationProbabilityMax[i]
		}
		var precipSum float64
		if i < len(daily.PrecipitationSum) {
			precipSum = daily.PrecipitationSum[i]
		}
		var uv float64
		if i < len(daily.UVIndexMax) {
			uv = daily.UVIndexMax[i]
		}
		out = append(out, DailyForecast{
			Date:          daily.Time[i],
			WeatherCode:   code,
			HighC:         highC,
			LowC:          lowC,
			PrecipProbMax: precip,
			PrecipSumMm:   precipSum,
			UVIndexMax:    uv,
		})
	}
	return out
}

func extractNextHours(currentISO string, hourly omHourly, limit int) []HourlyForecast {
	n := len(hourly.Time)
	if n == 0 || limit <= 0 {
		return []HourlyForecast{}
	}

	startIdx := 0
	if len(currentISO) >= 13 {
		currentHourPrefix := currentISO[:13] + ":00"
		for i, t := range hourly.Time {
			if t > currentHourPrefix {
				startIdx = i
				break
			}
		}
	}

	out := make([]HourlyForecast, 0, limit)
	for i := startIdx; i < n && len(out) < limit; i++ {
		var tempC float64
		if i < len(hourly.Temperature2m) {
			tempC = hourly.Temperature2m[i]
		}
		var code int
		if i < len(hourly.WeatherCode) {
			code = hourly.WeatherCode[i]
		}
		var precip int
		if i < len(hourly.PrecipitationProbability) {
			precip = hourly.PrecipitationProbability[i]
		}
		isDay := true
		if i < len(hourly.IsDay) {
			isDay = hourly.IsDay[i] == 1
		}

		out = append(out, HourlyForecast{
			Time:        hourly.Time[i],
			TempC:       tempC,
			WeatherCode: code,
			PrecipProb:  precip,
			IsDay:       isDay,
		})
	}
	return out
}

type MarineConditions struct {
	Tides       []TideEvent
	WaveHeightM *float64
}

var tideCache struct {
	sync.Mutex
	key       string
	byCity    map[string]MarineConditions
	fetchedAt time.Time
}

const tideCacheTTL = 30 * time.Minute

type omMarineLocation struct {
	UTCOffsetSeconds int            `json:"utc_offset_seconds"`
	Hourly           omMarineHourly `json:"hourly"`
}

type omMarineHourly struct {
	Time              []string   `json:"time"`
	SeaLevelHeightMSL []float64  `json:"sea_level_height_msl"`
	WaveHeight        []*float64 `json:"wave_height"`
}

func fetchAllTidesCached(cities []config.CityConfig, forceRefresh bool) map[string]MarineConditions {
	key := weatherCacheKey(cities)
	if !forceRefresh {
		tideCache.Lock()
		if tideCache.key == key && tideCache.byCity != nil && time.Since(tideCache.fetchedAt) < tideCacheTTL {
			cached := cloneTidesByCity(tideCache.byCity)
			tideCache.Unlock()
			return cached
		}
		tideCache.Unlock()
	}

	fresh, err := fetchAllTides(cities)
	if err == nil {
		tideCache.Lock()
		tideCache.key = key
		tideCache.byCity = cloneTidesByCity(fresh)
		tideCache.fetchedAt = time.Now()
		tideCache.Unlock()
		return fresh
	}

	tideCache.Lock()
	if tideCache.key == key && tideCache.byCity != nil {
		stale := cloneTidesByCity(tideCache.byCity)
		tideCache.Unlock()
		return stale
	}
	tideCache.Unlock()
	return nil
}

func fetchAllTides(cities []config.CityConfig) (map[string]MarineConditions, error) {
	if len(cities) == 0 {
		return map[string]MarineConditions{}, nil
	}
	lats := make([]string, len(cities))
	lons := make([]string, len(cities))
	for i, city := range cities {
		lats[i] = strconv.FormatFloat(city.Lat, 'f', 4, 64)
		lons[i] = strconv.FormatFloat(city.Lon, 'f', 4, 64)
	}
	params := url.Values{}
	params.Set("latitude", strings.Join(lats, ","))
	params.Set("longitude", strings.Join(lons, ","))
	params.Set("timezone", "auto")
	params.Set("hourly", "sea_level_height_msl,wave_height")
	params.Set("forecast_days", "2")
	body, err := weatherHTTPGet("https://marine-api.open-meteo.com/v1/marine?" + params.Encode())
	if err != nil {
		return nil, err
	}
	locations, err := decodeOpenMeteoSlice[omMarineLocation](body)
	if err != nil {
		return nil, err
	}
	if len(locations) == 0 {
		return nil, fmt.Errorf("marine forecast returned no locations")
	}

	byCity := make(map[string]MarineConditions, len(cities))
	now := time.Now().UTC()
	for i, city := range cities {
		if i >= len(locations) {
			break
		}
		location := locations[i]
		byCity[city.ID] = MarineConditions{
			Tides:       deriveTideEvents(now, location.UTCOffsetSeconds, location.Hourly),
			WaveHeightM: nextWaveHeight(now, location.UTCOffsetSeconds, location.Hourly),
		}
	}
	return byCity, nil
}

func deriveTideEvents(nowUTC time.Time, utcOffsetSeconds int, hourly omMarineHourly) []TideEvent {
	count := len(hourly.Time)
	if len(hourly.SeaLevelHeightMSL) < count {
		count = len(hourly.SeaLevelHeightMSL)
	}
	if count < 3 {
		return nil
	}
	layout := "2006-01-02T15:04"
	localNow, err := time.Parse(layout, nowUTC.Add(time.Duration(utcOffsetSeconds)*time.Second).Format(layout))
	if err != nil {
		return nil
	}

	events := make([]TideEvent, 0, 4)
	for i := 1; i < count-1; i++ {
		at, parseErr := time.Parse(layout, hourly.Time[i])
		if parseErr != nil || !at.After(localNow) {
			continue
		}
		before := hourly.SeaLevelHeightMSL[i-1]
		level := hourly.SeaLevelHeightMSL[i]
		after := hourly.SeaLevelHeightMSL[i+1]
		if level-before >= 0.05 && level-after >= 0.05 {
			events = append(events, TideEvent{Time: hourly.Time[i], Type: "high", HeightM: level})
		} else if before-level >= 0.05 && after-level >= 0.05 {
			events = append(events, TideEvent{Time: hourly.Time[i], Type: "low", HeightM: level})
		}
		if len(events) == 4 {
			break
		}
	}
	return events
}

func nextWaveHeight(nowUTC time.Time, utcOffsetSeconds int, hourly omMarineHourly) *float64 {
	count := len(hourly.Time)
	if len(hourly.WaveHeight) < count {
		count = len(hourly.WaveHeight)
	}
	layout := "2006-01-02T15:04"
	localNow, err := time.Parse(layout, nowUTC.Add(time.Duration(utcOffsetSeconds)*time.Second).Format(layout))
	if err != nil {
		return nil
	}
	for i := 0; i < count; i++ {
		at, parseErr := time.Parse(layout, hourly.Time[i])
		if parseErr != nil || at.Before(localNow) || hourly.WaveHeight[i] == nil {
			continue
		}
		value := *hourly.WaveHeight[i]
		return &value
	}
	return nil
}

func cloneTidesByCity(src map[string]MarineConditions) map[string]MarineConditions {
	if src == nil {
		return nil
	}
	out := make(map[string]MarineConditions, len(src))
	for cityID, conditions := range src {
		out[cityID] = MarineConditions{
			Tides:       append([]TideEvent(nil), conditions.Tides...),
			WaveHeightM: cloneFloatPointer(conditions.WaveHeightM),
		}
	}
	return out
}

func cloneFloatPointer(src *float64) *float64 {
	if src == nil {
		return nil
	}
	value := *src
	return &value
}
