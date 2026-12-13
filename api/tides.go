package handler

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"glance/config"
)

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
