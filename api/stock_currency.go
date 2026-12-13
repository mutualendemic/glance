package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	stockFXHTTPClient = &http.Client{Timeout: 6 * time.Second}
	usdToEURCacheMu sync.Mutex
	usdToEURCacheRate float64
	usdToEURCacheUntil time.Time
)

type frankfurterRateResponse struct {
	Rates map[string]float64 `json:"rates"`
}

func fetchUSDToEURRate() (float64, error) {
	now := time.Now()
	usdToEURCacheMu.Lock()
	if usdToEURCacheRate > 0 && now.Before(usdToEURCacheUntil) {
		rate := usdToEURCacheRate
		usdToEURCacheMu.Unlock()
		return rate, nil
	}
	usdToEURCacheMu.Unlock()

	req, err := http.NewRequest(http.MethodGet, "https://api.frankfurter.dev/v1/latest?base=USD&symbols=EUR", nil)
	if err != nil {
		return cachedUSDToEURRate(err)
	}
	req.Header.Set("User-Agent", "GlanceDashboard/1.0")
	resp, err := stockFXHTTPClient.Do(req)
	if err != nil {
		return cachedUSDToEURRate(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return cachedUSDToEURRate(fmt.Errorf("Frankfurter HTTP %d", resp.StatusCode))
	}

	var payload frankfurterRateResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&payload); err != nil {
		return cachedUSDToEURRate(err)
	}
	rate := payload.Rates["EUR"]
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return cachedUSDToEURRate(fmt.Errorf("invalid USD/EUR rate"))
	}

	usdToEURCacheMu.Lock()
	usdToEURCacheRate = rate
	usdToEURCacheUntil = now.Add(30 * time.Minute)
	usdToEURCacheMu.Unlock()
	return rate, nil
}

func cachedUSDToEURRate(err error) (float64, error) {
	usdToEURCacheMu.Lock()
	defer usdToEURCacheMu.Unlock()
	if usdToEURCacheRate > 0 {
		return usdToEURCacheRate, nil
	}
	return 0, err
}

func convertValueToEUR(value float64, currency string, rate float64) (float64, bool) {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "EUR":
		return value, true
	case "USD":
		return value * rate, true
	default:
		return value, false
	}
}

func convertStockQuoteToEUR(quote *StockQuote, rate float64) {
	if quote == nil || quote.Unavailable || quote.Format != "currency" {
		return
	}
	price, ok := convertValueToEUR(quote.Price, quote.Currency, rate)
	if !ok {
		return
	}
	quote.Price = price
	quote.Change, _ = convertValueToEUR(quote.Change, quote.Currency, rate)
	for i := range quote.Sparkline {
		quote.Sparkline[i], _ = convertValueToEUR(quote.Sparkline[i], quote.Currency, rate)
	}
	quote.MarketCap, _ = convertValueToEUR(quote.MarketCap, quote.Currency, rate)
	quote.Currency = "EUR"
}

func convertStockHeroToEUR(hero *StockHero, rate float64) {
	if hero == nil || hero.Format != "currency" {
		return
	}
	price, ok := convertValueToEUR(hero.Price, hero.Currency, rate)
	if !ok {
		return
	}
	hero.Price = price
	hero.Baseline, _ = convertValueToEUR(hero.Baseline, hero.Currency, rate)
	hero.Change, _ = convertValueToEUR(hero.Change, hero.Currency, rate)
	hero.MarketCap, _ = convertValueToEUR(hero.MarketCap, hero.Currency, rate)
	hero.ExtendedPrice, _ = convertValueToEUR(hero.ExtendedPrice, hero.Currency, rate)
	hero.ExtendedChange, _ = convertValueToEUR(hero.ExtendedChange, hero.Currency, rate)
	hero.RangeHigh, _ = convertValueToEUR(hero.RangeHigh, hero.Currency, rate)
	hero.RangeLow, _ = convertValueToEUR(hero.RangeLow, hero.Currency, rate)
	for i := range hero.Points {
		hero.Points[i].V, _ = convertValueToEUR(hero.Points[i].V, hero.Currency, rate)
	}
	hero.Currency = "EUR"
}
