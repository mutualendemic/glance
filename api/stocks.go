package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"glance/auth"
	"glance/config"
)

var (
	yahooChartPrimaryURL  = "https://query1.finance.yahoo.com/v8/finance/chart/"
	yahooChartFallbackURL = "https://query2.finance.yahoo.com/v8/finance/chart/"
	yahooSparkPrimaryURL  = "https://query1.finance.yahoo.com/v8/finance/spark"
	yahooSparkFallbackURL = "https://query2.finance.yahoo.com/v8/finance/spark"
	yahooCookieURL        = "https://fc.yahoo.com"
	yahooCrumbURL         = "https://query1.finance.yahoo.com/v1/test/getcrumb"
	yahooQuotePrimaryURL  = "https://query1.finance.yahoo.com/v7/finance/quote"
	yahooQuoteFallbackURL = "https://query2.finance.yahoo.com/v7/finance/quote"
	stocksHTTPClient      = &http.Client{Timeout: 8 * time.Second}
)

var (
	yfSessionMu      sync.Mutex
	yfSessionJar     http.CookieJar
	yfSessionCrumb   string
	yfSessionExpires time.Time

	yfQuoteCacheMu  sync.Mutex
	yfQuoteCache    map[string]yfQuoteMetaItem
	yfQuoteCacheKey string
	yfQuoteCacheExp time.Time

	nyLocOnce sync.Once
	nyLoc     *time.Location

	reValidStockSymbol = regexp.MustCompile(`^[A-Za-z0-9.^:=_-]{1,16}$`)
)

const (
	yahooUserAgent     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15"
	maxYahooBodyBytes  = 4 * 1024 * 1024
	maxYahooCrumbBytes = 4 * 1024
)

type StockPoint struct {
	T int64   `json:"t"` // Unix timestamp in seconds
	V float64 `json:"v"` // Value
}

type StockQuote struct {
	Symbol            string    `json:"symbol"`
	Label             string    `json:"label"`
	Name              string    `json:"name"`
	Format            string    `json:"format"`
	Currency          string    `json:"currency,omitempty"`
	Price             float64   `json:"price"`
	Change            float64   `json:"change"`
	ChangePct         float64   `json:"changePct"`
	ExtendedLabel     string    `json:"extendedLabel,omitempty"`
	ExtendedPrice     float64   `json:"extendedPrice,omitempty"`
	ExtendedChange    float64   `json:"extendedChange,omitempty"`
	ExtendedChangePct float64   `json:"extendedChangePct,omitempty"`
	MarketCap         float64   `json:"marketCap,omitempty"`
	Sparkline         []float64 `json:"sparkline"`
	Unavailable       bool      `json:"unavailable,omitempty"`
}

type StockHero struct {
	Symbol            string       `json:"symbol"`
	Label             string       `json:"label"`
	Name              string       `json:"name"`
	Format            string       `json:"format"`
	Currency          string       `json:"currency"`
	Exchange          string       `json:"exchange"`
	MarketState       string       `json:"marketState"`
	MarketTime        int64        `json:"marketTime,omitempty"`
	Range             string       `json:"range"`
	Price             float64      `json:"price"`
	Baseline          float64      `json:"baseline"`
	Change            float64      `json:"change"`
	ChangePct         float64      `json:"changePct"`
	MarketCap         float64      `json:"marketCap,omitempty"`
	EarningsTimestamp int64        `json:"earningsTimestamp,omitempty"`
	ExtendedLabel     string       `json:"extendedLabel,omitempty"`
	ExtendedPrice     float64      `json:"extendedPrice,omitempty"`
	ExtendedChange    float64      `json:"extendedChange,omitempty"`
	ExtendedChangePct float64      `json:"extendedChangePct,omitempty"`
	SessionStart      int64        `json:"sessionStart,omitempty"`
	RegularStart      int64        `json:"regularStart,omitempty"`
	RegularEnd        int64        `json:"regularEnd,omitempty"`
	SessionEnd        int64        `json:"sessionEnd,omitempty"`
	RangeHigh         float64      `json:"rangeHigh"`
	RangeLow          float64      `json:"rangeLow"`
	Points            []StockPoint `json:"points"`
}

type StocksResponse struct {
	Version      string       `json:"version"`
	FetchedAt    string       `json:"fetchedAt"`
	MarketHours  bool         `json:"marketHours"`
	DefaultRange string       `json:"defaultRange"`
	Hero         *StockHero   `json:"hero"`
	Quotes       []StockQuote `json:"quotes,omitempty"`
}

// Yahoo Finance v8 chart response structures.
type yfChartEnvelope struct {
	Chart struct {
		Result []yfChartResult `json:"result"`
		Error  *struct {
			Description string `json:"description"`
		} `json:"error"`
	} `json:"chart"`
}

type yfChartResult struct {
	Meta       yfChartMeta `json:"meta"`
	Timestamp  []int64     `json:"timestamp"`
	Indicators struct {
		Quote []struct {
			High  []*float64 `json:"high"`
			Low   []*float64 `json:"low"`
			Close []*float64 `json:"close"`
		} `json:"quote"`
	} `json:"indicators"`
}

type yfTradingPeriod struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

type yfChartMeta struct {
	Symbol               string  `json:"symbol"`
	ShortName            string  `json:"shortName"`
	LongName             string  `json:"longName"`
	Currency             string  `json:"currency"`
	ExchangeName         string  `json:"exchangeName"`
	MarketState          string  `json:"marketState"`
	RegularMarketTime    int64   `json:"regularMarketTime"`
	RegularMarketPrice   float64 `json:"regularMarketPrice"`
	FullDayPrice         float64 `json:"fulldayPrice"`
	FullDayChange        float64 `json:"fulldayChange"`
	FullDayChangePercent float64 `json:"fulldayChangePercent"`
	ChartPreviousClose   float64 `json:"chartPreviousClose"`
	PreviousClose        float64 `json:"previousClose"`
	RegularMarketHigh    float64 `json:"regularMarketDayHigh"`
	RegularMarketLow     float64 `json:"regularMarketDayLow"`
	CurrentTradingPeriod struct {
		Pre     yfTradingPeriod `json:"pre"`
		Regular yfTradingPeriod `json:"regular"`
		Post    yfTradingPeriod `json:"post"`
	} `json:"currentTradingPeriod"`
}

type yahooRangeSpec struct {
	Range    string
	Interval string
}

func mapStockRange(r string) (string, yahooRangeSpec) {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case "1w", "5d":
		return "1w", yahooRangeSpec{Range: "5d", Interval: "15m"}
	case "1m":
		return "1m", yahooRangeSpec{Range: "1mo", Interval: "1h"}
	case "ytd":
		return "ytd", yahooRangeSpec{Range: "ytd", Interval: "1d"}
	case "1y":
		return "1y", yahooRangeSpec{Range: "1y", Interval: "1d"}
	case "2y":
		return "2y", yahooRangeSpec{Range: "2y", Interval: "1wk"}
	case "5y":
		return "5y", yahooRangeSpec{Range: "5y", Interval: "1wk"}
	case "10y":
		return "10y", yahooRangeSpec{Range: "10y", Interval: "1mo"}
	case "all", "max":
		return "all", yahooRangeSpec{Range: "max", Interval: "1mo"}
	default:
		return "1d", yahooRangeSpec{Range: "1d", Interval: "5m"}
	}
}

func mapCardRangeSpec(normRange string, heroSpec yahooRangeSpec) yahooRangeSpec {
	if normRange == "1d" {
		return yahooRangeSpec{Range: "1d", Interval: "15m"}
	}
	return heroSpec
}

// StocksHandler serves GET /api/stocks on Vercel (and locally via cmd/devserver).
func StocksHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		auth.WriteJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !auth.RequireDashboardAccess(w, r) {
		return
	}

	cfg, version, isDevDisk, err := config.LoadNormalizedConfig()
	if err != nil {
		auth.WriteJSONError(w, http.StatusInternalServerError, fmt.Sprintf("invalid config: %v", err))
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

	if len(cfg.Stocks.Symbols) == 0 {
		auth.WriteJSONError(w, http.StatusInternalServerError, "no stock symbols configured")
		return
	}

	q := r.URL.Query()
	reqSymbol := strings.TrimSpace(q.Get("symbol"))
	reqRange := strings.TrimSpace(q.Get("range"))
	if reqRange == "" {
		reqRange = cfg.Stocks.DefaultRange
	}
	normRange, spec := mapStockRange(reqRange)
	chartOnly := q.Get("chartOnly") == "1" || strings.EqualFold(q.Get("chartOnly"), "true")

	// Resolve hero symbol metadata from configured watchlist (or allow ad-hoc symbol)
	heroCfg := cfg.Stocks.Symbols[0]
	if reqSymbol != "" {
		found := false
		for _, s := range cfg.Stocks.Symbols {
			if strings.EqualFold(s.Symbol, reqSymbol) {
				heroCfg = s
				found = true
				break
			}
		}
		if !found {
			upperSym := strings.ToUpper(reqSymbol)
			if !reValidStockSymbol.MatchString(upperSym) {
				auth.WriteJSONError(w, http.StatusBadRequest, "invalid stock symbol")
				return
			}
			heroCfg = config.StockSymbolConfig{
				Symbol: upperSym,
				Label:  upperSym,
				Name:   upperSym,
				Format: "currency",
			}
		}
	}

	var (
		hero    *StockHero
		heroErr error
		quotes  []StockQuote
		wg      sync.WaitGroup
	)

	includeHeroPrePost := normRange == "1d"

	// Fetch hero series (and reuse if chartOnly or non-1d)
	if chartOnly {
		heroRes, err := fetchYahooChart(heroCfg.Symbol, spec, includeHeroPrePost)
		if err != nil {
			log.Printf("[stocks/chart] hero %s (%s) failed: %v", heroCfg.Symbol, normRange, err)
			auth.WriteJSONError(w, http.StatusBadGateway, fmt.Sprintf("failed to fetch stock chart: %v", err))
			return
		}
		h := buildStockHero(heroCfg, normRange, heroRes)
		if cached, ok := lookupCachedQuoteMeta(h.Symbol); ok {
			applyQuoteMetaToHero(&h, cached)
		}
		hero = &h
	} else {
		symbols := cfg.Stocks.Symbols
		quotes = make([]StockQuote, len(symbols))
		cardSpec := mapCardRangeSpec(normRange, spec)

		allSyms := make([]string, len(symbols))
		heroInWatchlistIdx := -1
		for i, sc := range symbols {
			allSyms[i] = toYahooSymbol(sc.Symbol)
			if strings.EqualFold(sc.Symbol, heroCfg.Symbol) {
				heroInWatchlistIdx = i
			}
		}

		// Launch up to 3 concurrent batched RPCs:
		// 1) /v8/finance/spark for all 20 watchlist cards in a single call
		// 2) /v8/finance/chart/{hero} for high-res hero chart (+ after-hours on 1D) + range high/low
		// 3) /v7/finance/quote for batched marketCap + extended-hours (cached in memory so range switches use 0 RPCs)
		var (
			sparkMap  map[string]*yfChartResult
			quoteMeta map[string]yfQuoteMetaItem
		)

		wg.Add(1)
		go func() {
			defer wg.Done()
			sparkMap = fetchYahooSparkBatched(allSyms, cardSpec)
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := fetchYahooChart(heroCfg.Symbol, spec, includeHeroPrePost)
			if err != nil {
				heroErr = err
				return
			}
			h := buildStockHero(heroCfg, normRange, res)
			hero = &h
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			quoteMeta = fetchYahooQuoteMetaCached(allSyms)
		}()

		wg.Wait()

		// Populate quotes from batched spark response; collect any missing symbols for chart fallback
		var missingIdx []int
		for i, sc := range symbols {
			if res, ok := sparkMap[strings.ToUpper(toYahooSymbol(sc.Symbol))]; ok && hasValidPoints(res) {
				quotes[i] = buildStockQuote(sc, normRange, res)
				if meta, ok := quoteMeta[strings.ToUpper(toYahooSymbol(sc.Symbol))]; ok && meta.Currency != "" {
					quotes[i].Currency = meta.Currency
				}
			} else {
				missingIdx = append(missingIdx, i)
			}
		}

		// Automatic per-symbol fallback ONLY for symbols missing from batched spark response
		if len(missingIdx) > 0 {
			var fbWg sync.WaitGroup
			sem := make(chan struct{}, 8)
			for _, idx := range missingIdx {
				fbWg.Add(1)
				go func(i int, item config.StockSymbolConfig) {
					defer fbWg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()

					res, err := fetchYahooChart(item.Symbol, cardSpec, false)
					if err != nil {
						log.Printf("[stocks/chart] fallback %s (%s) failed: %v", item.Symbol, normRange, err)
						quotes[i] = StockQuote{
							Symbol:      item.Symbol,
							Label:       item.Label,
							Name:        item.Name,
							Format:      item.Format,
							Sparkline:   []float64{},
							Unavailable: true,
						}
						return
					}
					quotes[i] = buildStockQuote(item, normRange, res)
				}(idx, symbols[idx])
			}
			fbWg.Wait()
		}

		// Fallback hero from spark if dedicated chart call failed
		if hero == nil && heroInWatchlistIdx >= 0 {
			if res, ok := sparkMap[strings.ToUpper(toYahooSymbol(heroCfg.Symbol))]; ok && res != nil {
				h := buildStockHero(heroCfg, normRange, res)
				hero = &h
				heroErr = nil
			}
		}

		// Keep the selected hero's matching card 100% consistent with hero price/change
		if hero != nil && heroInWatchlistIdx >= 0 && !quotes[heroInWatchlistIdx].Unavailable {
			quotes[heroInWatchlistIdx].Price = hero.Price
			quotes[heroInWatchlistIdx].Change = hero.Change
			quotes[heroInWatchlistIdx].ChangePct = hero.ChangePct
			if hero.ExtendedPrice > 0 && hero.ExtendedLabel != "" {
				quotes[heroInWatchlistIdx].ExtendedLabel = hero.ExtendedLabel
				quotes[heroInWatchlistIdx].ExtendedPrice = hero.ExtendedPrice
				quotes[heroInWatchlistIdx].ExtendedChange = hero.ExtendedChange
				quotes[heroInWatchlistIdx].ExtendedChangePct = hero.ExtendedChangePct
			}
		}

		// Attach cached/fetched market caps & extended hours to quotes and hero
		if len(quoteMeta) > 0 {
			for i := range quotes {
				if meta, ok := quoteMeta[strings.ToUpper(toYahooSymbol(quotes[i].Symbol))]; ok {
					if meta.MarketCap > 0 {
						quotes[i].MarketCap = meta.MarketCap
					}
					applyQuoteMetaToQuote(&quotes[i], meta)
				}
			}
			if hero != nil {
				if meta, ok := quoteMeta[strings.ToUpper(toYahooSymbol(hero.Symbol))]; ok {
					applyQuoteMetaToHero(hero, meta)
				}
			}
		}

		if hero == nil && heroErr != nil {
			log.Printf("[stocks/chart] hero %s (%s) failed with no spark fallback: %v", heroCfg.Symbol, normRange, heroErr)
			auth.WriteJSONError(w, http.StatusBadGateway, fmt.Sprintf("failed to fetch stocks: %v", heroErr))
			return
		}
	}

	if usdToEURRate, rateErr := fetchUSDToEURRate(); rateErr == nil {
		convertStockHeroToEUR(hero, usdToEURRate)
		for i := range quotes {
			convertStockQuoteToEUR(&quotes[i], usdToEURRate)
		}
	} else {
		log.Printf("[stocks/fx] USD-to-EUR conversion unavailable: %v", rateErr)
	}

	marketHours := isUSMarketHoursNow(time.Now().UTC())
	resp := StocksResponse{
		Version:      version,
		FetchedAt:    time.Now().UTC().Format(time.RFC3339),
		MarketHours:  marketHours,
		DefaultRange: cfg.Stocks.DefaultRange,
		Hero:         hero,
		Quotes:       quotes,
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if isDevDisk || auth.IsRequired() {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		maxAge := 300
		if chartOnly && normRange != "1d" && normRange != "1w" {
			maxAge = 600
		} else if marketHours {
			maxAge = 60
		}
		w.Header().Set("Cache-Control", fmt.Sprintf("public, s-maxage=%d, stale-while-revalidate=%d", maxAge, maxAge))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(resp)
}

var (
	stockFXHTTPClient  = &http.Client{Timeout: 6 * time.Second}
	usdToEURCacheMu    sync.Mutex
	usdToEURCacheRate  float64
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

// toYahooSymbol maps common exchange-prefixed tickers to Yahoo Finance notation.
// Yahoo uses the .F suffix for Frankfurt listings (for example YSON.F).
func toYahooSymbol(symbol string) string {
	if strings.HasPrefix(strings.ToUpper(symbol), "FRA:") {
		return strings.ToUpper(strings.TrimSpace(symbol[4:])) + ".F"
	}
	return symbol
}

func fetchYahooChart(symbol string, spec yahooRangeSpec, includePrePost bool) (*yfChartResult, error) {
	escaped := url.PathEscape(toYahooSymbol(symbol))
	params := url.Values{}
	params.Set("range", spec.Range)
	params.Set("interval", spec.Interval)
	if includePrePost {
		params.Set("includePrePost", "true")
	} else {
		params.Set("includePrePost", "false")
	}
	qs := params.Encode()

	urls := []string{
		yahooChartPrimaryURL + escaped + "?" + qs,
		yahooChartFallbackURL + escaped + "?" + qs,
	}

	var lastErr error
	for _, u := range urls {
		res, err := fetchYahooChartFromURL(u)
		if err == nil {
			return res, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func yahooHTTPGet(client *http.Client, reqURL string) ([]byte, int, error) {
	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", yahooUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, resp.StatusCode, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxYahooBodyBytes))
	return body, resp.StatusCode, err
}

func fetchYahooChartFromURL(reqURL string) (*yfChartResult, error) {
	body, status, err := yahooHTTPGet(stocksHTTPClient, reqURL)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("yahoo chart returned status %d", status)
	}

	var env yfChartEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	if env.Chart.Error != nil {
		return nil, fmt.Errorf("yahoo chart error: %s", env.Chart.Error.Description)
	}
	if len(env.Chart.Result) == 0 {
		return nil, fmt.Errorf("empty yahoo chart result")
	}
	return &env.Chart.Result[0], nil
}

// fetchYahooSparkBatched fetches close-price sparklines for up to 20 symbols per HTTP request
// via Yahoo Finance's /v8/finance/spark endpoint (chunking automatically if >20 symbols).
func fetchYahooSparkBatched(symbols []string, spec yahooRangeSpec) map[string]*yfChartResult {
	out := make(map[string]*yfChartResult, len(symbols))
	if len(symbols) == 0 {
		return out
	}

	const batchSize = 20
	for start := 0; start < len(symbols); start += batchSize {
		end := start + batchSize
		if end > len(symbols) {
			end = len(symbols)
		}
		chunk := symbols[start:end]
		partial := fetchYahooSparkChunk(chunk, spec)
		for k, v := range partial {
			out[k] = v
		}
	}
	return out
}

func fetchYahooSparkChunk(symbols []string, spec yahooRangeSpec) map[string]*yfChartResult {
	params := url.Values{}
	params.Set("symbols", strings.Join(symbols, ","))
	params.Set("range", spec.Range)
	params.Set("interval", spec.Interval)
	params.Set("includePrePost", "false")
	qs := params.Encode()

	urls := []string{
		yahooSparkPrimaryURL + "?" + qs,
		yahooSparkFallbackURL + "?" + qs,
	}

	var lastStatus int
	var lastErr error
	for _, u := range urls {
		body, status, err := yahooHTTPGet(stocksHTTPClient, u)
		if err != nil || status != http.StatusOK {
			lastStatus, lastErr = status, err
			continue
		}

		parsed := decodeYahooSparkBody(body)
		if len(parsed) > 0 {
			return parsed
		}
		lastStatus = status
	}
	log.Printf("[stocks/spark] chunk (%d symbols, range=%s) failed: status=%d err=%v", len(symbols), spec.Range, lastStatus, lastErr)
	return nil
}

// decodeYahooSparkBody supports both Yahoo /v8/finance/spark response shapes:
// 1) {"spark":{"result":[{"symbol":"NVDA","response":[{meta,timestamp,indicators}]}]}}
// 2) {"NVDA":{"symbol":"NVDA","chartPreviousClose":...,"timestamp":[...],"close":[...]}}
func decodeYahooSparkBody(body []byte) map[string]*yfChartResult {
	out := make(map[string]*yfChartResult)

	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil {
		return out
	}

	// Format 1: {"spark": {"result": [...]}}
	if sparkRaw, ok := root["spark"]; ok {
		var spark struct {
			Result []struct {
				Symbol   string          `json:"symbol"`
				Response []yfChartResult `json:"response"`
			} `json:"result"`
		}
		if err := json.Unmarshal(sparkRaw, &spark); err == nil && len(spark.Result) > 0 {
			for _, item := range spark.Result {
				if len(item.Response) == 0 {
					continue
				}
				r := item.Response[0]
				sym := item.Symbol
				if sym == "" {
					sym = r.Meta.Symbol
				}
				if sym != "" {
					copyR := r
					out[strings.ToUpper(sym)] = &copyR
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}

	// Format 2: Root-keyed {"NVDA": {...}, "AAPL": {...}}
	type flatSparkEntry struct {
		Symbol             string          `json:"symbol"`
		RegularMarketPrice float64         `json:"regularMarketPrice"`
		ChartPreviousClose float64         `json:"chartPreviousClose"`
		PreviousClose      float64         `json:"previousClose"`
		Timestamp          []int64         `json:"timestamp"`
		Close              []*float64      `json:"close"`
		Response           []yfChartResult `json:"response"`
		Meta               *yfChartMeta    `json:"meta"`
		Indicators         *struct {
			Quote []struct {
				High  []*float64 `json:"high"`
				Low   []*float64 `json:"low"`
				Close []*float64 `json:"close"`
			} `json:"quote"`
		} `json:"indicators"`
	}

	for key, raw := range root {
		lowerKey := strings.ToLower(key)
		if lowerKey == "spark" || lowerKey == "error" || lowerKey == "finance" {
			continue
		}
		var entry flatSparkEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			continue
		}
		sym := entry.Symbol
		if sym == "" {
			sym = key
		}
		if len(entry.Response) > 0 {
			copyR := entry.Response[0]
			out[strings.ToUpper(sym)] = &copyR
			continue
		}
		if entry.Indicators != nil && len(entry.Indicators.Quote) > 0 {
			r := yfChartResult{
				Timestamp: entry.Timestamp,
			}
			if entry.Meta != nil {
				r.Meta = *entry.Meta
			} else {
				r.Meta = yfChartMeta{
					Symbol:             sym,
					RegularMarketPrice: entry.RegularMarketPrice,
					ChartPreviousClose: entry.ChartPreviousClose,
					PreviousClose:      entry.PreviousClose,
				}
			}
			r.Indicators.Quote = entry.Indicators.Quote
			out[strings.ToUpper(sym)] = &r
			continue
		}
		if len(entry.Close) > 0 && len(entry.Timestamp) > 0 {
			r := yfChartResult{
				Meta: yfChartMeta{
					Symbol:             sym,
					RegularMarketPrice: entry.RegularMarketPrice,
					ChartPreviousClose: entry.ChartPreviousClose,
					PreviousClose:      entry.PreviousClose,
				},
				Timestamp: entry.Timestamp,
			}
			r.Indicators.Quote = []struct {
				High  []*float64 `json:"high"`
				Low   []*float64 `json:"low"`
				Close []*float64 `json:"close"`
			}{{Close: entry.Close}}
			out[strings.ToUpper(sym)] = &r
		}
	}

	return out
}

func hasValidPoints(res *yfChartResult) bool {
	if res == nil || len(res.Timestamp) == 0 || len(res.Indicators.Quote) == 0 {
		return false
	}
	closes := res.Indicators.Quote[0].Close
	n := len(res.Timestamp)
	if len(closes) < n {
		n = len(closes)
	}
	for i := 0; i < n; i++ {
		if closes[i] != nil && !math.IsNaN(*closes[i]) && !math.IsInf(*closes[i], 0) {
			return true
		}
	}
	return false
}

func extractValidPoints(res *yfChartResult) []StockPoint {
	if res == nil || len(res.Timestamp) == 0 || len(res.Indicators.Quote) == 0 {
		return []StockPoint{}
	}
	closes := res.Indicators.Quote[0].Close
	n := len(res.Timestamp)
	if len(closes) < n {
		n = len(closes)
	}
	pts := make([]StockPoint, 0, n)
	for i := 0; i < n; i++ {
		if closes[i] == nil {
			continue
		}
		v := *closes[i]
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		pts = append(pts, StockPoint{T: res.Timestamp[i], V: v})
	}
	return pts
}

func downsamplePoints(pts []StockPoint, maxPoints int) []StockPoint {
	n := len(pts)
	if n <= maxPoints || maxPoints < 2 {
		return pts
	}
	out := make([]StockPoint, 0, maxPoints)
	step := float64(n-1) / float64(maxPoints-1)
	for i := 0; i < maxPoints-1; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx >= n {
			idx = n - 1
		}
		out = append(out, pts[idx])
	}
	out = append(out, pts[n-1])
	return out
}

func resolvePrevClose(meta yfChartMeta, pts []StockPoint) float64 {
	if meta.PreviousClose > 0 {
		return meta.PreviousClose
	}
	if meta.ChartPreviousClose > 0 {
		return meta.ChartPreviousClose
	}
	if len(pts) > 0 {
		return pts[0].V
	}
	return meta.RegularMarketPrice
}

func resolvePrice(meta yfChartMeta, pts []StockPoint) float64 {
	if meta.RegularMarketPrice > 0 {
		return meta.RegularMarketPrice
	}
	if len(pts) > 0 {
		return pts[len(pts)-1].V
	}
	return 0
}

func buildStockQuote(cfg config.StockSymbolConfig, normRange string, res *yfChartResult) StockQuote {
	pts := extractValidPoints(res)
	price := resolvePrice(res.Meta, pts)
	prevClose := resolvePrevClose(res.Meta, pts)

	baseline := prevClose
	if normRange != "1d" && len(pts) > 0 {
		baseline = pts[0].V
	} else if baseline <= 0 && len(pts) > 0 {
		baseline = pts[0].V
	}

	change := price - baseline
	var changePct float64
	if baseline > 0 {
		changePct = (change / baseline) * 100
	}

	sparkPts := downsamplePoints(pts, 24)
	spark := make([]float64, len(sparkPts))
	for i, p := range sparkPts {
		spark[i] = p.V
	}

	name := cfg.Name
	if name == "" {
		if res.Meta.ShortName != "" {
			name = res.Meta.ShortName
		} else {
			name = cfg.Label
		}
	}

	return StockQuote{
		Symbol:    cfg.Symbol,
		Label:     cfg.Label,
		Name:      name,
		Format:    cfg.Format,
		Currency:  res.Meta.Currency,
		Price:     price,
		Change:    change,
		ChangePct: changePct,
		Sparkline: spark,
	}
}

func computeRangeHighLow(normRange string, res *yfChartResult, pts []StockPoint, price float64, minTimestamp int64) (float64, float64) {
	hasVal := false
	minV := 0.0
	maxV := 0.0

	consider := func(v float64) {
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return
		}
		if !hasVal {
			minV = v
			maxV = v
			hasVal = true
			return
		}
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}

	if res != nil && len(res.Indicators.Quote) > 0 {
		q := res.Indicators.Quote[0]
		ts := res.Timestamp
		for i, h := range q.High {
			if minTimestamp > 0 && i < len(ts) && ts[i] < minTimestamp {
				continue
			}
			if h != nil {
				consider(*h)
			}
		}
		for i, l := range q.Low {
			if minTimestamp > 0 && i < len(ts) && ts[i] < minTimestamp {
				continue
			}
			if l != nil {
				consider(*l)
			}
		}
	}

	// Fallback / merge with valid close points
	for _, p := range pts {
		consider(p.V)
	}
	consider(price)

	if normRange == "1d" && res != nil {
		if res.Meta.RegularMarketHigh > 0 {
			consider(res.Meta.RegularMarketHigh)
		}
		if res.Meta.RegularMarketLow > 0 {
			consider(res.Meta.RegularMarketLow)
		}
	}

	if !hasVal {
		return 0, 0
	}
	return maxV, minV
}

func buildStockHero(cfg config.StockSymbolConfig, normRange string, res *yfChartResult) StockHero {
	allPts := extractValidPoints(res)
	price := resolvePrice(res.Meta, allPts)
	prevClose := resolvePrevClose(res.Meta, allPts)

	marketState := res.Meta.MarketState
	if marketState == "" {
		if isUSMarketHoursNow(time.Now().UTC()) {
			marketState = "REGULAR"
		} else {
			marketState = "CLOSED"
		}
	}

	var (
		pts               = allPts
		sessionStart      int64
		regularStart      int64
		regularEnd        int64
		sessionEnd        int64
		extendedLabel     string
		extendedPrice     float64
		extendedChange    float64
		extendedChangePct float64
		minRangeTs        int64
	)

	// Yahoo's full-day quote can include a live extended-hours price that is not
	// present in regularMarketPrice. Use it as the current 1D value outside the
	// regular session; the percentage is the extended-hours move from the close.
	if normRange == "1d" && strings.ToUpper(marketState) != "REGULAR" && res.Meta.FullDayPrice > 0 {
		extendedLabel = "After Hours"
		extendedPrice = res.Meta.FullDayPrice
		extendedChange = res.Meta.FullDayChange
		if extendedChange == 0 && price > 0 {
			extendedChange = extendedPrice - price
		}
		extendedChangePct = res.Meta.FullDayChangePercent
		if extendedChangePct == 0 && price > 0 {
			extendedChangePct = (extendedChange / price) * 100
		}
	}

	// On 1D hero chart:
	// - During PRE-market or the first 3 hours of Regular trading (before 9:30 AM PT / 12:30 PM ET),
	//   keep the active pre-market lead-in (up to 3h before open) so early-morning charts have rich context.
	// - Once >=3h into Regular trading (or once After Hours begins), focus full width on Regular + After Hours.
	if normRange == "1d" && res != nil {
		tp := res.Meta.CurrentTradingPeriod
		if tp.Regular.Start > 0 && tp.Regular.End > tp.Regular.Start {
			regularStart = tp.Regular.Start
			regularEnd = tp.Regular.End

			upperState := strings.ToUpper(marketState)
			hasPrePoints := false
			hasPostPoints := false
			var lastAllT int64
			for _, p := range allPts {
				if p.T < regularStart {
					hasPrePoints = true
				}
				if p.T > regularEnd {
					hasPostPoints = true
				}
				if p.T > lastAllT {
					lastAllT = p.T
				}
			}

			isEarlyRegular := !hasPostPoints && lastAllT >= regularStart && lastAllT < regularStart+3*3600
			showPreMarket := hasPrePoints && (upperState == "PRE" || isEarlyRegular)

			if showPreMarket {
				pmStart := regularStart - 3*3600
				if tp.Pre.Start > pmStart {
					pmStart = tp.Pre.Start
				}
				filtered := make([]StockPoint, 0, len(allPts))
				for _, p := range allPts {
					if p.T >= pmStart {
						filtered = append(filtered, p)
					}
				}
				if len(filtered) >= 2 {
					pts = filtered
					minRangeTs = pmStart
				}
				sessionStart = pmStart
				sessionEnd = regularEnd
			} else {
				// Filter to Regular + After-Hours (>= regularStart) when regular/post points exist
				filtered := make([]StockPoint, 0, len(allPts))
				for _, p := range allPts {
					if p.T >= regularStart {
						filtered = append(filtered, p)
					}
				}
				if len(filtered) >= 2 {
					pts = filtered
					minRangeTs = regularStart
				}
				sessionStart = regularStart
				if hasPostPoints {
					lastT := pts[len(pts)-1].T
					sessionEnd = tp.Post.End
					if lastT > sessionEnd {
						sessionEnd = lastT
					}
				} else {
					sessionEnd = regularEnd
				}
			}

			// Fallback extended-hours summary from 1D chart tail (overridden if /v7/quote provides official quote)
			if hasPostPoints && len(pts) > 0 && price > 0 {
				lastPt := pts[len(pts)-1]
				if lastPt.T > regularEnd && lastPt.V > 0 {
					extendedLabel = "After Hours"
					extendedPrice = lastPt.V
					extendedChange = lastPt.V - price
					extendedChangePct = (extendedChange / price) * 100
				}
			} else if upperState == "PRE" && len(pts) > 0 && prevClose > 0 {
				lastPt := pts[len(pts)-1]
				if lastPt.T < regularStart && lastPt.V > 0 {
					extendedLabel = "Pre-Market"
					extendedPrice = lastPt.V
					extendedChange = lastPt.V - prevClose
					extendedChangePct = (extendedChange / prevClose) * 100
				}
			}
		}
	}

	rangeHigh, rangeLow := computeRangeHighLow(normRange, res, pts, price, minRangeTs)

	baseline := prevClose
	if normRange != "1d" && len(pts) > 0 {
		baseline = pts[0].V
	} else if baseline <= 0 && len(pts) > 0 {
		baseline = pts[0].V
	}

	change := price - baseline
	var changePct float64
	if baseline > 0 {
		changePct = (change / baseline) * 100
	}

	name := cfg.Name
	if name == "" {
		if res.Meta.ShortName != "" {
			name = res.Meta.ShortName
		} else if res.Meta.LongName != "" {
			name = res.Meta.LongName
		} else {
			name = cfg.Label
		}
	}

	marketTime := res.Meta.RegularMarketTime
	if marketTime <= 0 && len(pts) > 0 {
		marketTime = pts[len(pts)-1].T
	}

	return StockHero{
		Symbol:            cfg.Symbol,
		Label:             cfg.Label,
		Name:              name,
		Format:            cfg.Format,
		Currency:          res.Meta.Currency,
		Exchange:          res.Meta.ExchangeName,
		MarketState:       marketState,
		MarketTime:        marketTime,
		Range:             normRange,
		Price:             price,
		Baseline:          baseline,
		Change:            change,
		ChangePct:         changePct,
		ExtendedLabel:     extendedLabel,
		ExtendedPrice:     extendedPrice,
		ExtendedChange:    extendedChange,
		ExtendedChangePct: extendedChangePct,
		SessionStart:      sessionStart,
		RegularStart:      regularStart,
		RegularEnd:        regularEnd,
		SessionEnd:        sessionEnd,
		RangeHigh:         rangeHigh,
		RangeLow:          rangeLow,
		Points:            downsamplePoints(pts, 160),
	}
}

func applyQuoteMetaToQuote(quote *StockQuote, meta yfQuoteMetaItem) {
	if quote == nil {
		return
	}
	state := strings.ToUpper(meta.MarketState)
	if state == "PRE" && meta.PreMarketPrice > 0 {
		quote.ExtendedLabel = "Pre-Market"
		quote.ExtendedPrice = meta.PreMarketPrice
		quote.ExtendedChange = meta.PreMarketChange
		quote.ExtendedChangePct = meta.PreMarketChangePercent
	} else if state != "REGULAR" && meta.PostMarketPrice > 0 {
		quote.ExtendedLabel = "After Hours"
		quote.ExtendedPrice = meta.PostMarketPrice
		quote.ExtendedChange = meta.PostMarketChange
		quote.ExtendedChangePct = meta.PostMarketChangePercent
	}
	if quote.ExtendedPrice > 0 && quote.ExtendedChange == 0 {
		quote.ExtendedChange = quote.ExtendedPrice - quote.Price
	}
	if quote.ExtendedPrice > 0 && quote.ExtendedChangePct == 0 && quote.Price > 0 {
		quote.ExtendedChangePct = (quote.ExtendedChange / quote.Price) * 100
	}
}

func applyQuoteMetaToHero(hero *StockHero, meta yfQuoteMetaItem) {
	if hero == nil {
		return
	}
	if meta.MarketCap > 0 {
		hero.MarketCap = meta.MarketCap
	}
	if hero.MarketTime <= 0 && meta.RegularMarketTime > 0 {
		hero.MarketTime = meta.RegularMarketTime
	}
	earningsTs := meta.EarningsTimestamp
	if earningsTs <= 0 {
		earningsTs = meta.EarningsTimestampStart
	}
	if earningsTs > 0 {
		hero.EarningsTimestamp = earningsTs
	}
	state := strings.ToUpper(hero.MarketState)
	if state == "" {
		state = strings.ToUpper(meta.MarketState)
	}
	if state == "PRE" && meta.PreMarketPrice > 0 {
		hero.ExtendedLabel = "Pre-Market"
		hero.ExtendedPrice = meta.PreMarketPrice
		hero.ExtendedChange = meta.PreMarketChange
		hero.ExtendedChangePct = meta.PreMarketChangePercent
	} else if state != "REGULAR" && meta.PostMarketPrice > 0 {
		hero.ExtendedLabel = "After Hours"
		hero.ExtendedPrice = meta.PostMarketPrice
		hero.ExtendedChange = meta.PostMarketChange
		hero.ExtendedChangePct = meta.PostMarketChangePercent
	}
}

func loadNYLocation() *time.Location {
	nyLocOnce.Do(func() {
		if loc, err := time.LoadLocation("America/New_York"); err == nil {
			nyLoc = loc
		}
	})
	return nyLoc
}

func nowInET(nowUTC time.Time) time.Time {
	if loc := loadNYLocation(); loc != nil {
		return nowUTC.In(loc)
	}
	// Fallback to EST (UTC-5) if tzdata is missing
	return nowUTC.Add(-5 * time.Hour)
}

// isUSMarketHoursNow checks US regular + brief buffer hours (Mon-Fri 9:25-16:30 ET),
// falling back to UTC-5 if OS tzdata is unavailable.
func isUSMarketHoursNow(nowUTC time.Time) bool {
	et := nowInET(nowUTC)
	wd := et.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return false
	}
	mins := et.Hour()*60 + et.Minute()
	return mins >= 9*60+25 && mins <= 16*60+30
}

type yfQuoteMetaItem struct {
	Symbol                  string  `json:"symbol"`
	Currency                string  `json:"currency"`
	MarketState             string  `json:"marketState"`
	MarketCap               float64 `json:"marketCap"`
	RegularMarketTime       int64   `json:"regularMarketTime"`
	EarningsTimestamp       int64   `json:"earningsTimestamp"`
	EarningsTimestampStart  int64   `json:"earningsTimestampStart"`
	PreMarketPrice          float64 `json:"preMarketPrice"`
	PreMarketChange         float64 `json:"preMarketChange"`
	PreMarketChangePercent  float64 `json:"preMarketChangePercent"`
	PostMarketPrice         float64 `json:"postMarketPrice"`
	PostMarketChange        float64 `json:"postMarketChange"`
	PostMarketChangePercent float64 `json:"postMarketChangePercent"`
}

type yfQuoteEnvelope struct {
	QuoteResponse struct {
		Result []yfQuoteMetaItem `json:"result"`
	} `json:"quoteResponse"`
}

func lookupCachedQuoteMeta(symbol string) (yfQuoteMetaItem, bool) {
	yfQuoteCacheMu.Lock()
	defer yfQuoteCacheMu.Unlock()
	if yfQuoteCache == nil || time.Now().After(yfQuoteCacheExp) {
		return yfQuoteMetaItem{}, false
	}
	item, ok := yfQuoteCache[strings.ToUpper(symbol)]
	return item, ok
}

func isUSExtendedHoursNow(nowUTC time.Time) bool {
	et := nowInET(nowUTC)
	wd := et.Weekday()
	if wd == time.Saturday || wd == time.Sunday {
		return false
	}
	mins := et.Hour()*60 + et.Minute()
	return mins >= 4*60 && mins <= 20*60+15
}

func getYahooSession(forceRefresh bool) (http.CookieJar, string, error) {
	yfSessionMu.Lock()
	defer yfSessionMu.Unlock()

	if !forceRefresh && yfSessionJar != nil && yfSessionCrumb != "" && time.Now().Before(yfSessionExpires) {
		return yfSessionJar, yfSessionCrumb, nil
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, "", err
	}
	client := &http.Client{
		Timeout:   6 * time.Second,
		Jar:       jar,
		Transport: stocksHTTPClient.Transport,
	}

	// 1. Grab Yahoo consent/session cookie
	cookieReq, err := http.NewRequest(http.MethodGet, yahooCookieURL, nil)
	if err != nil {
		return nil, "", err
	}
	cookieReq.Header.Set("User-Agent", yahooUserAgent)
	if resp, err := client.Do(cookieReq); err == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}

	// 2. Fetch crumb token using session cookie
	crumbReq, err := http.NewRequest(http.MethodGet, yahooCrumbURL, nil)
	if err != nil {
		return nil, "", err
	}
	crumbReq.Header.Set("User-Agent", yahooUserAgent)
	crumbResp, err := client.Do(crumbReq)
	if err != nil {
		return nil, "", err
	}
	defer crumbResp.Body.Close()

	crumbBytes, err := io.ReadAll(io.LimitReader(crumbResp.Body, maxYahooCrumbBytes))
	if err != nil {
		return nil, "", err
	}
	crumb := strings.TrimSpace(string(crumbBytes))
	if crumbResp.StatusCode != http.StatusOK || crumb == "" || strings.HasPrefix(crumb, "{") {
		return nil, "", fmt.Errorf("failed to get yahoo crumb (status %d)", crumbResp.StatusCode)
	}

	yfSessionJar = jar
	yfSessionCrumb = crumb
	yfSessionExpires = time.Now().Add(30 * time.Minute)
	return jar, crumb, nil
}

func fetchYahooQuoteMetaCached(symbols []string) map[string]yfQuoteMetaItem {
	if len(symbols) == 0 {
		return nil
	}
	cacheKey := strings.ToUpper(strings.Join(symbols, ","))

	yfQuoteCacheMu.Lock()
	if yfQuoteCache != nil && yfQuoteCacheKey == cacheKey && time.Now().Before(yfQuoteCacheExp) {
		cached := yfQuoteCache
		yfQuoteCacheMu.Unlock()
		return cached
	}
	yfQuoteCacheMu.Unlock()

	var lastStatus int
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		jar, crumb, err := getYahooSession(attempt > 0)
		if err != nil {
			lastErr = err
			log.Printf("[stocks/quote] yahoo session attempt %d failed: %v", attempt+1, err)
			continue
		}

		client := &http.Client{
			Timeout:   6 * time.Second,
			Jar:       jar,
			Transport: stocksHTTPClient.Transport,
		}

		params := url.Values{}
		params.Set("symbols", strings.Join(symbols, ","))
		params.Set("fields", "currency,marketCap,marketState,regularMarketTime,earningsTimestamp,earningsTimestampStart,preMarketPrice,preMarketChange,preMarketChangePercent,postMarketPrice,postMarketChange,postMarketChangePercent")
		params.Set("crumb", crumb)
		qs := params.Encode()

		urls := []string{
			yahooQuotePrimaryURL + "?" + qs,
			yahooQuoteFallbackURL + "?" + qs,
		}

		needRefresh := false
		for _, u := range urls {
			body, status, err := yahooHTTPGet(client, u)
			if err != nil {
				lastErr = err
				continue
			}
			lastStatus = status
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				needRefresh = true
				break
			}
			if status != http.StatusOK {
				continue
			}

			var env yfQuoteEnvelope
			if err := json.Unmarshal(body, &env); err != nil {
				lastErr = err
				continue
			}
			out := make(map[string]yfQuoteMetaItem, len(env.QuoteResponse.Result))
			for _, item := range env.QuoteResponse.Result {
				if item.Symbol != "" {
					out[strings.ToUpper(item.Symbol)] = item
				}
			}

			ttl := 15 * time.Minute
			if isUSExtendedHoursNow(time.Now().UTC()) {
				ttl = 60 * time.Second
			}
			yfQuoteCacheMu.Lock()
			yfQuoteCache = out
			yfQuoteCacheKey = cacheKey
			yfQuoteCacheExp = time.Now().Add(ttl)
			yfQuoteCacheMu.Unlock()
			return out
		}

		if !needRefresh {
			break
		}
	}
	log.Printf("[stocks/quote] quote meta failed (%d symbols): status=%d err=%v", len(symbols), lastStatus, lastErr)
	return nil
}
