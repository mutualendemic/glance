package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"glance/config"
)

func TestToYahooSymbolConvertsFrankfurtPrefix(t *testing.T) {
	if got := toYahooSymbol("FRA:YSON"); got != "YSON.F" {
		t.Fatalf("toYahooSymbol(FRA:YSON) = %q, want YSON.F", got)
	}
	if got := toYahooSymbol("aapl"); got != "aapl" {
		t.Fatalf("toYahooSymbol(aapl) = %q, want unchanged symbol", got)
	}
}

func TestApplyQuoteMetaToQuoteUsesExtendedSessionMove(t *testing.T) {
	quote := StockQuote{Symbol: "ANT", Price: 100, Change: -1, ChangePct: -1}
	applyQuoteMetaToQuote(&quote, yfQuoteMetaItem{MarketState: "POST", PostMarketPrice: 102, PostMarketChange: 2, PostMarketChangePercent: 2})
	if quote.ExtendedLabel != "After Hours" || quote.ExtendedPrice != 102 || quote.ExtendedChangePct != 2 {
		t.Fatalf("expected quote to retain its after-hours move, got %+v", quote)
	}
}

func TestBuildStockHeroUsesYahooFullDayQuoteAfterHours(t *testing.T) {
	result := &yfChartResult{}
	result.Meta.MarketState = "POST"
	result.Meta.RegularMarketPrice = 100
	result.Meta.PreviousClose = 98
	result.Meta.FullDayPrice = 102
	result.Meta.FullDayChange = 2
	result.Meta.FullDayChangePercent = 2

	hero := buildStockHero(config.StockSymbolConfig{Symbol: "ANT", Label: "ANT", Format: "currency"}, "1d", result)
	if hero.ExtendedLabel != "After Hours" || hero.ExtendedPrice != 102 || hero.ExtendedChange != 2 || hero.ExtendedChangePct != 2 {
		t.Fatalf("expected the extended-hours quote to populate the current 1D display, got %+v", hero)
	}
}

func TestMapStockRange(t *testing.T) {
	cases := []struct {
		in           string
		wantNorm     string
		wantYahooRng string
	}{
		{"1d", "1d", "1d"},
		{"1w", "1w", "5d"},
		{"1m", "1m", "1mo"},
		{"ytd", "ytd", "ytd"},
		{"1y", "1y", "1y"},
		{"2y", "2y", "2y"},
		{"5y", "5y", "5y"},
		{"10y", "10y", "10y"},
		{"all", "all", "max"},
		{"unknown", "1d", "1d"},
	}
	for _, tc := range cases {
		norm, spec := mapStockRange(tc.in)
		if norm != tc.wantNorm || spec.Range != tc.wantYahooRng {
			t.Fatalf("mapStockRange(%q) = (%q, %+v), want (%q, %q)", tc.in, norm, spec, tc.wantNorm, tc.wantYahooRng)
		}
	}
}

func TestDownsamplePointsPreservesEnds(t *testing.T) {
	pts := make([]StockPoint, 300)
	for i := range pts {
		pts[i] = StockPoint{T: int64(1000 + i*60), V: float64(100 + i)}
	}
	out := downsamplePoints(pts, 140)
	if len(out) != 140 {
		t.Fatalf("expected 140 points, got %d", len(out))
	}
	if out[0] != pts[0] || out[len(out)-1] != pts[len(pts)-1] {
		t.Fatalf("endpoints not preserved: first=%+v last=%+v", out[0], out[len(out)-1])
	}
}

func TestConvertStockValuesToEUR(t *testing.T) {
	quote := StockQuote{
		Format:    "currency",
		Currency:  "USD",
		Price:     100,
		Change:    2,
		MarketCap: 1_000_000_000,
		Sparkline: []float64{98, 100},
	}
	convertStockQuoteToEUR(&quote, 0.9)
	if quote.Currency != "EUR" || math.Abs(quote.Price-90) > 0.001 || math.Abs(quote.Change-1.8) > 0.001 {
		t.Fatalf("quote not converted to EUR: %+v", quote)
	}
	if math.Abs(quote.MarketCap-900_000_000) > 0.001 || math.Abs(quote.Sparkline[0]-88.2) > 0.001 {
		t.Fatalf("quote market cap or sparkline not converted: %+v", quote)
	}

	hero := StockHero{
		Format:    "currency",
		Currency:  "USD",
		Price:     100,
		Baseline:  90,
		Change:    10,
		RangeHigh: 110,
		RangeLow:  80,
		Points:    []StockPoint{{T: 1, V: 100}},
	}
	convertStockHeroToEUR(&hero, 0.9)
	if hero.Currency != "EUR" || math.Abs(hero.Points[0].V-90) > 0.001 || math.Abs(hero.RangeLow-72) > 0.001 {
		t.Fatalf("hero chart not converted to EUR: %+v", hero)
	}
}

func TestStocksHandlerEndToEndAndChartOnly(t *testing.T) {
	mockChart := `{
		"chart": {
			"result": [{
				"meta": {
					"symbol": "^GSPC",
					"shortName": "S&P 500",
					"currency": "USD",
					"exchangeName": "SNP",
					"marketState": "REGULAR",
					"regularMarketPrice": 5920.5,
					"chartPreviousClose": 5880.0,
					"regularMarketDayHigh": 5930.0,
					"regularMarketDayLow": 5875.0,
					"fiftyTwoWeekHigh": 6010.0,
					"fiftyTwoWeekLow": 4800.0,
					"regularMarketVolume": 2150000000
				},
				"timestamp": [1732113000, 1732113300, 1732113600, 1732113900],
				"indicators": {
					"quote": [{
						"high": [5902.0, null, 5918.0, 5928.0],
						"low": [5882.0, null, 5900.0, 5912.0],
						"close": [5890.0, null, 5910.0, 5920.5]
					}]
				}
			}],
			"error": null
		}
	}`

	var chartCalls int32
	var sparkCalls int32
	var quoteCalls int32

	origClient := stocksHTTPClient
	origFXClient := stockFXHTTPClient
	usdToEURCacheMu.Lock()
	origFXRate := usdToEURCacheRate
	origFXExpiry := usdToEURCacheUntil
	usdToEURCacheRate = 0
	usdToEURCacheUntil = time.Time{}
	usdToEURCacheMu.Unlock()
	stockFXHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewBufferString(`{"rates":{"EUR":1.0}}`)),
		}, nil
	})}
	stocksHTTPClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "fc.yahoo.com" {
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     http.Header{"Set-Cookie": []string{"A3=testcookie; Path=/"}},
					Body:       io.NopCloser(bytes.NewBufferString("")),
				}, nil
			}
			if r.URL.Path == "/v1/test/getcrumb" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/plain"}},
					Body:       io.NopCloser(bytes.NewBufferString("testcrumb123")),
				}, nil
			}
			if r.URL.Path == "/v7/finance/quote" {
				atomic.AddInt32(&quoteCalls, 1)
				mockQuotes := `{"quoteResponse":{"result":[{"symbol":"ANT","marketState":"POST","marketCap":200000000000},{"symbol":"GOOG","marketState":"POST","marketCap":2450000000000},{"symbol":"NVDA","marketState":"POST","marketCap":3420000000000,"postMarketPrice":146.2,"postMarketChange":3.85,"postMarketChangePercent":2.71},{"symbol":"^GSPC","marketCap":0}]}}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewBufferString(mockQuotes)),
				}, nil
			}
			if r.URL.Path == "/v8/finance/spark" {
				atomic.AddInt32(&sparkCalls, 1)
				syms := strings.Split(r.URL.Query().Get("symbols"), ",")
				payload := make(map[string]any, len(syms))
				for _, sym := range syms {
					payload[sym] = map[string]any{
						"symbol":             sym,
						"regularMarketPrice": 5920.5,
						"chartPreviousClose": 5880.0,
						"timestamp":          []int64{1732113000, 1732113300, 1732113600, 1732113900},
						"close":              []any{5890.0, nil, 5910.0, 5920.5},
					}
				}
				b, _ := json.Marshal(payload)
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewReader(b)),
				}, nil
			}
			atomic.AddInt32(&chartCalls, 1)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewBufferString(mockChart)),
			}, nil
		}),
	}
	defer func() {
		stocksHTTPClient = origClient
		stockFXHTTPClient = origFXClient
		usdToEURCacheMu.Lock()
		usdToEURCacheRate = origFXRate
		usdToEURCacheUntil = origFXExpiry
		usdToEURCacheMu.Unlock()
		yfSessionMu.Lock()
		yfSessionJar = nil
		yfSessionCrumb = ""
		yfSessionMu.Unlock()
		yfQuoteCacheMu.Lock()
		yfQuoteCache = nil
		yfQuoteCacheKey = ""
		yfQuoteCacheMu.Unlock()
	}()

	// Full load (hero + 20 watchlist quotes) should only make 1 spark RPC + 1 hero chart RPC
	req := httptest.NewRequest(http.MethodGet, "/api/stocks?symbol=%5EGSPC&range=1d", nil)
	rec := httptest.NewRecorder()
	StocksHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if atomic.LoadInt32(&sparkCalls) != 1 || atomic.LoadInt32(&chartCalls) != 1 {
		t.Fatalf("expected 1 batched spark call and 1 hero chart call, got spark=%d chart=%d",
			atomic.LoadInt32(&sparkCalls), atomic.LoadInt32(&chartCalls))
	}

	var full StocksResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &full); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if full.Hero == nil || full.Hero.Label != "S&P 500" || full.Hero.Format != "points" {
		t.Fatalf("unexpected hero: %+v", full.Hero)
	}
	if len(full.Hero.Points) != 3 {
		t.Fatalf("expected 3 non-null points, got %d", len(full.Hero.Points))
	}
	if math.Abs(full.Hero.Change-40.5) > 0.01 {
		t.Fatalf("expected 1D change 40.5, got %v", full.Hero.Change)
	}
	if full.Hero.RangeHigh != 5930.0 || full.Hero.RangeLow != 5875.0 {
		t.Fatalf("expected 1D range 5875..5930, got %v..%v", full.Hero.RangeLow, full.Hero.RangeHigh)
	}
	if len(full.Quotes) != 20 {
		t.Fatalf("expected 20 watchlist quotes, got %d", len(full.Quotes))
	}
	if full.Quotes[0].Symbol != "ANT" {
		t.Fatalf("expected first quote ANT, got %+v", full.Quotes[0])
	}
	if full.Quotes[1].Symbol != "NVDA" {
		t.Fatalf("expected second quote NVDA, got %+v", full.Quotes[1])
	}
	if full.Quotes[5].Symbol != "GOOG" || full.Quotes[5].MarketCap != 2450000000000 {
		t.Fatalf("expected sixth quote GOOG with marketCap 2.45T, got %+v", full.Quotes[5])
	}
	if full.Quotes[1].MarketCap != 3420000000000 {
		t.Fatalf("expected second quote NVDA with marketCap 3.42T, got %+v", full.Quotes[1])
	}

	// chartOnly=1 for 1y timeframe switching
	req2 := httptest.NewRequest(http.MethodGet, "/api/stocks?symbol=NVDA&range=1y&chartOnly=1", nil)
	rec2 := httptest.NewRecorder()
	StocksHandler(rec2, req2)

	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 for chartOnly, got %d", rec2.Code)
	}
	var chartResp StocksResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &chartResp); err != nil {
		t.Fatalf("invalid chartOnly json: %v", err)
	}
	if chartResp.Hero == nil || chartResp.Hero.Range != "1y" || len(chartResp.Quotes) != 0 {
		t.Fatalf("unexpected chartOnly response: %+v", chartResp)
	}
	// Multi-day change should compare against first point (5920.5 - 5890.0 = 30.5)
	if math.Abs(chartResp.Hero.Change-30.5) > 0.01 {
		t.Fatalf("expected 1y change 30.5, got %v", chartResp.Hero.Change)
	}
	if chartResp.Hero.RangeHigh != 5928.0 || chartResp.Hero.RangeLow != 5882.0 {
		t.Fatalf("expected 1y range 5882..5928, got %v..%v", chartResp.Hero.RangeLow, chartResp.Hero.RangeHigh)
	}

	// Full load for 1y range should compute all 20 card changes against 1y baseline
	req3 := httptest.NewRequest(http.MethodGet, "/api/stocks?symbol=NVDA&range=1y", nil)
	rec3 := httptest.NewRecorder()
	StocksHandler(rec3, req3)

	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 for full 1y load, got %d", rec3.Code)
	}
	var full1Y StocksResponse
	if err := json.Unmarshal(rec3.Body.Bytes(), &full1Y); err != nil {
		t.Fatalf("invalid 1y json: %v", err)
	}
	if len(full1Y.Quotes) != 20 {
		t.Fatalf("expected 20 quotes on 1y load, got %d", len(full1Y.Quotes))
	}
	if math.Abs(full1Y.Quotes[0].Change-30.5) > 0.01 {
		t.Fatalf("expected 1y card change 30.5, got %v", full1Y.Quotes[0].Change)
	}
	// Quote meta should have been served from in-memory cache on 2nd full load (only 1 total /v7/quote RPC)
	if atomic.LoadInt32(&quoteCalls) != 1 {
		t.Fatalf("expected cached /v7/quote meta (1 total call), got %d", atomic.LoadInt32(&quoteCalls))
	}
	if full1Y.Hero == nil || full1Y.Hero.MarketCap != 3420000000000 {
		t.Fatalf("expected cached marketCap on NVDA hero, got %+v", full1Y.Hero)
	}
}

func TestDecodeYahooSparkBodyFormats(t *testing.T) {
	// Format 1: {"spark":{"result":[{"symbol":"NVDA","response":[...]}]}}
	wrapped := `{
		"spark": {
			"result": [{
				"symbol": "NVDA",
				"response": [{
					"meta": {"symbol": "NVDA", "regularMarketPrice": 145.5, "chartPreviousClose": 140.0},
					"timestamp": [1732113000, 1732113900],
					"indicators": {"quote": [{"close": [141.0, 145.5]}]}
				}]
			}]
		}
	}`
	m1 := decodeYahooSparkBody([]byte(wrapped))
	if res, ok := m1["NVDA"]; !ok || res.Meta.RegularMarketPrice != 145.5 || len(extractValidPoints(res)) != 2 {
		t.Fatalf("wrapped spark decode failed: %+v", m1)
	}

	// Format 2: Root-keyed flat {"AAPL": {"chartPreviousClose":..., "timestamp":[...], "close":[...]}}
	flat := `{
		"AAPL": {
			"symbol": "AAPL",
			"chartPreviousClose": 220.0,
			"timestamp": [1732113000, 1732113900],
			"close": [221.0, 224.25]
		}
	}`
	m2 := decodeYahooSparkBody([]byte(flat))
	if res, ok := m2["AAPL"]; !ok || res.Meta.ChartPreviousClose != 220.0 || len(extractValidPoints(res)) != 2 {
		t.Fatalf("flat spark decode failed: %+v", m2)
	}
}

func TestStocksHandlerRejectsInvalidAdHocSymbol(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/stocks?symbol=BAD%20SYMBOL!!&chartOnly=1", nil)
	rec := httptest.NewRecorder()
	StocksHandler(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid ad-hoc symbol, got %d: %s", rec.Code, rec.Body.String())
	}
}
