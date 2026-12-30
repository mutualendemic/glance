import type { ComponentChildren } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import type {
  StockCardMetric,
  StockHero,
  StockPoint,
  StockQuote,
  StockRange,
  StocksResponse,
  TimeFormat,
} from '../types';
import {
  STOCK_RANGES,
  formatChartTooltipTime,
  formatExchangeName,
  formatHeroValue,
  formatMarketCap,
  formatMarketState,
  formatMarketTimestamp,
  formatStockDelta,
  formatStockPct,
  formatStockValue,
} from '../utils/stocks';
import { StockChart } from './StockChart';
import { StockCard } from './StockCard';
import { StockLogo } from './StockLogo';
import { readStorage, readStorageJSON, writeStorage, writeStorageJSON } from '../utils/storage';

export var STOCKS_STORAGE_KEY = 'glance:lastStocks:v6';
// Keep this shorter than the dashboard's usual per-slide dwell time so the
// watchlist advances before the carousel leaves the Stocks slide.
var STOCK_AUTO_ROTATE_MS = 8 * 1000;
var STOCKS_PER_PAGE = 10;
var STOCKS_MOBILE_PORTRAIT_PER_PAGE = 9;
var STOCKS_AUTO_ROTATE_KEY = 'glance:stocks-auto-rotate:v1';

interface StocksDashboardProps {
  isActive: boolean;
  rotationActivation?: number;
  slideShowActive?: boolean;
  preload?: boolean;
  timeFormat: TimeFormat;
  cardMetric: StockCardMetric;
  defaultSymbol?: string;
  defaultRange?: StockRange;
  idleResetSeconds?: number;
  activityTick?: number;
  onUnauthorized?: () => void;
  controls?: ComponentChildren;
}

var STOCK_RANGE_STORAGE_KEY = 'glance:stockRange:v1';

// The chart timeframe is a per-device setting (unlike the selected symbol)
function readStoredRange(): StockRange | null {
  var saved = readStorage(STOCK_RANGE_STORAGE_KEY) as StockRange | null;
  if (saved) {
    for (var i = 0; i < STOCK_RANGES.length; i++) {
      if (STOCK_RANGES[i].id === saved) return saved;
    }
  }
  return null;
}

function writeStoredRange(rng: StockRange): void {
  writeStorage(STOCK_RANGE_STORAGE_KEY, rng);
}

function readCachedStocks(): StocksResponse | null {
  var parsed = readStorageJSON<StocksResponse>(STOCKS_STORAGE_KEY);
  if (parsed && parsed.hero && parsed.quotes && parsed.quotes.length > 0) {
    return parsed;
  }
  return null;
}

function writeCachedStocks(data: StocksResponse): void {
  writeStorageJSON(STOCKS_STORAGE_KEY, data);
}

export function StocksDashboard(props: StocksDashboardProps) {
  var defaultSymbol = props.defaultSymbol || 'GOOG';
  var defaultRange: StockRange = props.defaultRange || '1d';

  var initialCacheRef = useRef<StocksResponse | null | undefined>(undefined);
  if (initialCacheRef.current === undefined) {
    initialCacheRef.current = readCachedStocks();
  }
  var initialCache = initialCacheRef.current;

  var _heroState = useState<StockHero | null>(function () {
    return initialCache && initialCache.hero && initialCache.hero.symbol === defaultSymbol
      ? initialCache.hero
      : null;
  });
  var hero = _heroState[0];
  var setHero = _heroState[1];

  var _quotesState = useState<StockQuote[]>(function () {
    return initialCache && initialCache.quotes ? initialCache.quotes : [];
  });
  var quotes = _quotesState[0];
  var setQuotes = _quotesState[1];

  var _symbolState = useState<string>(function () {
    return defaultSymbol;
  });
  var selectedSymbol = _symbolState[0];
  var setSelectedSymbol = _symbolState[1];

  var _rangeState = useState<StockRange>(function () {
    var stored = readStoredRange();
    if (stored) return stored;
    return initialCache && initialCache.hero && initialCache.hero.range
      ? initialCache.hero.range
      : defaultRange;
  });
  var selectedRange = _rangeState[0];
  var setSelectedRange = _rangeState[1];

  var _chartLoadingState = useState<boolean>(false);
  var isChartLoading = _chartLoadingState[0];
  var setIsChartLoading = _chartLoadingState[1];

  var _cardsLoadingState = useState<boolean>(false);
  var isCardsLoading = _cardsLoadingState[0];
  var setIsCardsLoading = _cardsLoadingState[1];

  var _staleState = useState<boolean>(false);
  var isStale = _staleState[0];
  var setIsStale = _staleState[1];

  var _errorState = useState<string | null>(null);
  var loadError = _errorState[0];
  var setLoadError = _errorState[1];

  var _scrubState = useState<StockPoint | null>(null);
  var scrubPoint = _scrubState[0];
  var setScrubPoint = _scrubState[1];

  var _portraitState = useState<boolean>(function () {
    return window.matchMedia('(max-width: 760px) and (orientation: portrait)').matches;
  });
  var isCompactPortrait = _portraitState[0];
  var setIsCompactPortrait = _portraitState[1];
  useEffect(function () {
    function updateOrientation() {
      setIsCompactPortrait(window.matchMedia('(max-width: 760px) and (orientation: portrait)').matches);
    }
    window.addEventListener('resize', updateOrientation);
    return function () { window.removeEventListener('resize', updateOrientation); };
  }, []);

  var _pageState = useState<number>(0);
  var pageIndex = _pageState[0];
  var setPageIndex = _pageState[1];
  var _autoRotateState = useState<boolean>(false);
  var autoRotate = _autoRotateState[0];
  var setAutoRotate = _autoRotateState[1];
  useEffect(function () {
    if (props.rotationActivation && props.rotationActivation > 0) {
      setAutoRotate(true);
      writeStorageJSON(STOCKS_AUTO_ROTATE_KEY, true);
    }
  }, [props.rotationActivation]);
  var swipeStartRef = useRef<{ x: number; y: number } | null>(null);
  var suppressSwipeClickRef = useRef<boolean>(false);

  var pollTimerRef = useRef<number | null>(null);
  var reqSeqRef = useRef<number>(0);
  var hasLoadedOnceRef = useRef<boolean>(false);
  var selectedSymbolRef = useRef<string>(selectedSymbol);
  var previousDefaultSymbolRef = useRef<string>(defaultSymbol);
  var selectedRangeRef = useRef<StockRange>(selectedRange);
  var rangeQuotesCacheRef = useRef<{ [rng: string]: StockQuote[] }>({});
  var heroCacheRef = useRef<{ [key: string]: { hero: StockHero; ts: number } }>({});
  var marketHoursRef = useRef<boolean>(false);
  var lastFullFetchMsRef = useRef<number>(0);
  var isActiveRef = useRef<boolean>(props.isActive);
  var heroRef = useRef<StockHero | null>(hero);
  selectedSymbolRef.current = selectedSymbol;
  selectedRangeRef.current = selectedRange;
  isActiveRef.current = props.isActive;
  heroRef.current = hero;

  function fetchStocks(
    symbol: string,
    range: StockRange,
    chartOnly: boolean,
    showLoading?: boolean
  ) {
    var seq = ++reqSeqRef.current;
    if (chartOnly && showLoading !== false) {
      setIsChartLoading(true);
    } else if (!chartOnly && showLoading) {
      setIsChartLoading(true);
      setIsCardsLoading(true);
    }

    var qs =
      '?symbol=' +
      encodeURIComponent(symbol) +
      '&range=' +
      encodeURIComponent(range) +
      (chartOnly ? '&chartOnly=1' : '');

    return fetch('/api/stocks' + qs, { cache: 'no-cache', credentials: 'same-origin' })
      .then(function (resp) {
        if (resp.status === 401) {
          if (props.onUnauthorized) props.onUnauthorized();
          return null;
        }
        if (!resp.ok) {
          throw new Error('HTTP ' + String(resp.status));
        }
        return resp.json();
      })
      .then(function (json: StocksResponse | null) {
        if (seq !== reqSeqRef.current || !json) return json;
        marketHoursRef.current = Boolean(json.marketHours);
        if (json.hero) {
          heroCacheRef.current[json.hero.symbol + ':' + json.hero.range] = {
            hero: json.hero,
            ts: Date.now(),
          };
          setHero(json.hero);
        }
        if (!chartOnly && json.quotes && json.quotes.length > 0) {
          lastFullFetchMsRef.current = Date.now();
          rangeQuotesCacheRef.current[range] = json.quotes;
          setQuotes(json.quotes);
          writeCachedStocks(json);
        }
        setIsStale(false);
        setLoadError(null);
        setIsChartLoading(false);
        setIsCardsLoading(false);
        return json;
      })
      .catch(function (err) {
        if (seq !== reqSeqRef.current) return null;
        setIsStale(true);
        setLoadError(err && err.message ? String(err.message) : 'Network error');
        setIsChartLoading(false);
        setIsCardsLoading(false);
        return null;
      });
  }

  useEffect(function () {
    var previousDefault = previousDefaultSymbolRef.current;
    previousDefaultSymbolRef.current = defaultSymbol;
    if (!defaultSymbol || defaultSymbol === previousDefault || selectedSymbolRef.current !== previousDefault) {
      return;
    }
    selectedSymbolRef.current = defaultSymbol;
    setSelectedSymbol(defaultSymbol);
    setScrubPoint(null);
    var cachedHero = heroCacheRef.current[defaultSymbol + ':' + selectedRangeRef.current];
    setHero(cachedHero ? cachedHero.hero : null);
    if (isActiveRef.current && !cachedHero) {
      fetchStocks(defaultSymbol, selectedRangeRef.current, true, true);
    }
  }, [defaultSymbol]);

  // Quietly preload Stocks once after boot while inactive so first slide rotation is instant
  useEffect(
    function () {
      if (!props.preload || props.isActive || hasLoadedOnceRef.current) {
        return;
      }
      hasLoadedOnceRef.current = true;
      fetchStocks(selectedSymbolRef.current, selectedRangeRef.current, false, false);
    },
    [props.preload, props.isActive]
  );

  // Fetch on visit to Stocks slide and poll while active (2m market hours / 15m off-hours)
  useEffect(
    function () {
      if (!props.isActive) {
        if (pollTimerRef.current !== null) {
          window.clearTimeout(pollTimerRef.current);
          pollTimerRef.current = null;
        }
        return;
      }

      var cancelled = false;

      function scheduleNext(marketHours: boolean, hadError: boolean) {
        if (cancelled) return;
        if (pollTimerRef.current !== null) {
          window.clearTimeout(pollTimerRef.current);
        }
        var delayMs = hadError
          ? 60 * 1000
          : marketHours
            ? 2 * 60 * 1000
            : 15 * 60 * 1000;
        pollTimerRef.current = window.setTimeout(runPoll, delayMs);
      }

      function runPoll() {
        fetchStocks(selectedSymbolRef.current, selectedRangeRef.current, false).then(
          function (res) {
            if (cancelled) return;
            hasLoadedOnceRef.current = true;
            scheduleNext(Boolean(res && res.marketHours), !res);
          }
        );
      }

      // If quietly preloaded within the last 60s and hero matches current selection, skip immediate duplicate fetch
      var curHero = heroRef.current;
      var heroMatches = Boolean(
        curHero &&
          curHero.symbol === selectedSymbolRef.current &&
          curHero.range === selectedRangeRef.current
      );
      if (
        heroMatches &&
        lastFullFetchMsRef.current > 0 &&
        Date.now() - lastFullFetchMsRef.current < 60 * 1000
      ) {
        scheduleNext(marketHoursRef.current, false);
      } else {
        runPoll();
      }

      return function () {
        cancelled = true;
        if (pollTimerRef.current !== null) {
          window.clearTimeout(pollTimerRef.current);
          pollTimerRef.current = null;
        }
      };
    },
    [props.isActive]
  );

  // Auto-return the Stocks hero to the default symbol after the idle period
  // (the timeframe is a saved setting and stays as chosen)
  var idleResetSec =
    typeof props.idleResetSeconds === 'number' && props.idleResetSeconds >= 5
      ? props.idleResetSeconds
      : 60;
  useEffect(
    function () {
      if (selectedSymbol === defaultSymbol) {
        return;
      }
      var id = window.setTimeout(function () {
        var rng = selectedRangeRef.current;
        setScrubPoint(null);
        setSelectedSymbol(defaultSymbol);

        var cachedHero = heroCacheRef.current[defaultSymbol + ':' + rng];
        if (cachedHero) {
          setHero(cachedHero.hero);
        }
        if (isActiveRef.current && !cachedHero) {
          fetchStocks(defaultSymbol, rng, true, false);
        }
      }, idleResetSec * 1000);

      return function () {
        window.clearTimeout(id);
      };
    },
    [selectedSymbol, defaultSymbol, idleResetSec, props.activityTick]
  );

  function handleSelectSymbol(sym: string) {
    if (sym === selectedSymbol && hero && hero.symbol === sym) return;
    setScrubPoint(null);
    setSelectedSymbol(sym);

    var cacheKey = sym + ':' + selectedRange;
    var cached = heroCacheRef.current[cacheKey];
    var ttlMs = marketHoursRef.current ? 60 * 1000 : 10 * 60 * 1000;
    if (cached) {
      setHero(cached.hero);
      if (Date.now() - cached.ts < ttlMs) {
        return;
      }
      // Stale hit: paint immediately, refresh silently without dimming chart
      fetchStocks(sym, selectedRange, true, false);
      return;
    }
    fetchStocks(sym, selectedRange, true, true);
  }

  // Mobile portrait shows fewer, wider cards for readable labels.
  var stocksPerPage = isCompactPortrait ? STOCKS_MOBILE_PORTRAIT_PER_PAGE : STOCKS_PER_PAGE;
  var stocksPerRow = isCompactPortrait ? 3 : 5;
  // Auto-rotate the selected stock tile; switch grid pages when the next tile is off-page.
  var pageCount = Math.max(1, Math.ceil(quotes.length / stocksPerPage));
  useEffect(function () {
    if (pageIndex >= pageCount) setPageIndex(pageCount - 1);
  }, [pageIndex, pageCount]);
  useEffect(function () {
    var selectedIndex = quotes.findIndex(function (quote) { return quote.symbol === selectedSymbol; });
    if (selectedIndex >= 0) setPageIndex(Math.floor(selectedIndex / stocksPerPage));
  }, [isCompactPortrait, quotes, selectedSymbol, stocksPerPage]);
  useEffect(
    function () {
      if (!props.isActive || !props.slideShowActive || !autoRotate || quotes.length <= 1) return;
      var timer = window.setTimeout(function () {
        var currentIndex = quotes.findIndex(function (quote) {
          return quote.symbol === selectedSymbolRef.current;
        });
        var nextIndex = (currentIndex + 1 + quotes.length) % quotes.length;
        var next = quotes[nextIndex];
        if (!next) return;
        setPageIndex(Math.floor(nextIndex / stocksPerPage));
        handleSelectSymbol(next.symbol);
      }, STOCK_AUTO_ROTATE_MS);
      return function () { window.clearTimeout(timer); };
    },
    [props.isActive, props.slideShowActive, autoRotate, quotes, selectedSymbol, selectedRange, hero, stocksPerPage]
  );

  function navigatePage(delta: number) {
    if (pageCount <= 1) return;
    setPageIndex(function (current) { return (current + delta + pageCount) % pageCount; });
  }

  function handleGridTouchStart(event: TouchEvent) {
    var target = event.target as Element;
    if (target && target.closest && target.closest('.stocks-grid-controls')) {
      swipeStartRef.current = null;
      return;
    }
    if (event.touches.length !== 1) { swipeStartRef.current = null; return; }
    swipeStartRef.current = { x: event.touches[0].clientX, y: event.touches[0].clientY };
  }

  function handleGridTouchEnd(event: TouchEvent) {
    var target = event.target as Element;
    var start = swipeStartRef.current;
    swipeStartRef.current = null;
    if (target && target.closest && target.closest('.stocks-grid-controls')) return;
    if (!start || event.changedTouches.length !== 1) return;
    var dx = event.changedTouches[0].clientX - start.x;
    var dy = event.changedTouches[0].clientY - start.y;
    if (Math.abs(dx) < 55 || Math.abs(dx) < Math.abs(dy) * 1.25 || pageCount <= 1) return;
    event.preventDefault();
    event.stopPropagation();
    suppressSwipeClickRef.current = true;
    window.setTimeout(function () { suppressSwipeClickRef.current = false; }, 500);
    navigatePage(dx < 0 ? 1 : -1);
  }

  function handleGridClickCapture(event: MouseEvent) {
    if (!suppressSwipeClickRef.current) return;
    event.preventDefault();
    event.stopPropagation();
    suppressSwipeClickRef.current = false;
  }

  function toggleAutoRotate() {
    var next = !autoRotate;
    setAutoRotate(next);
    writeStorageJSON(STOCKS_AUTO_ROTATE_KEY, next);
  }

  function handleSelectRange(rng: StockRange) {
    if (rng === selectedRange) return;
    setScrubPoint(null);
    setSelectedRange(rng);
    writeStoredRange(rng);

    var cachedHero = heroCacheRef.current[selectedSymbol + ':' + rng];
    if (cachedHero) {
      setHero(cachedHero.hero);
    }
    var cachedQuotes = rangeQuotesCacheRef.current[rng];
    if (cachedQuotes && cachedQuotes.length > 0) {
      setQuotes(cachedQuotes);
    }
    fetchStocks(selectedSymbol, rng, false, !cachedQuotes);
  }

  var showExtendedAsCurrent = Boolean(hero && !scrubPoint && hero.range === '1d' && (hero.extendedPrice || 0) > 0 && hero.extendedLabel);
  var displayPrice = hero ? (scrubPoint ? scrubPoint.v : showExtendedAsCurrent ? (hero.extendedPrice || hero.price) : hero.price) : 0;
  var displayChange = hero
    ? scrubPoint
      ? scrubPoint.v - hero.baseline
      : showExtendedAsCurrent
        ? (hero.extendedChange !== undefined ? hero.extendedChange : hero.change)
        : hero.change
    : 0;
  var displayChangePct = hero
    ? scrubPoint
      ? hero.baseline > 0
        ? ((scrubPoint.v - hero.baseline) / hero.baseline) * 100
        : 0
      : showExtendedAsCurrent
        ? (hero.extendedChangePct !== undefined ? hero.extendedChangePct : hero.changePct)
        : hero.changePct
    : 0;
  var isPositive = hero ? (showExtendedAsCurrent && hero.extendedChange !== undefined ? hero.extendedChange >= 0 : hero.change >= 0) : true;
  var isDisplayPositive = displayChange >= 0;
  var marketInfo = hero ? formatMarketState(hero.marketState) : null;
  var earningsBadge: { label: string; isSoon: boolean } | null = null;
  if (hero && hero.earningsTimestamp && hero.earningsTimestamp > 0) {
    var nowD = new Date();
    var todayMidnight = new Date(nowD.getFullYear(), nowD.getMonth(), nowD.getDate()).getTime();
    var earnD = new Date(hero.earningsTimestamp * 1000);
    var earnMidnight = new Date(earnD.getFullYear(), earnD.getMonth(), earnD.getDate()).getTime();
    var diffDays = Math.round((earnMidnight - todayMidnight) / 86400000);
    if (diffDays === 0) {
      earningsBadge = { label: 'Earnings Today', isSoon: true };
    } else if (diffDays === 1) {
      earningsBadge = { label: 'Earnings Tomorrow', isSoon: true };
    } else if (diffDays > 1 && diffDays <= 30) {
      earningsBadge = {
        label: 'Earnings in ' + String(diffDays) + 'd',
        isSoon: diffDays <= 7,
      };
    }
  }

  // Dynamic Low / High for the selected timeframe (uses backend full-series bounds, with points fallback)
  var rangeLow = hero && hero.rangeLow && hero.rangeLow > 0 ? hero.rangeLow : 0;
  var rangeHigh = hero && hero.rangeHigh && hero.rangeHigh > 0 ? hero.rangeHigh : 0;
  if (hero && (rangeLow <= 0 || rangeHigh <= 0) && hero.points && hero.points.length > 0) {
    var minP = hero.points[0].v;
    var maxP = hero.points[0].v;
    for (var k = 1; k < hero.points.length; k++) {
      if (hero.points[k].v < minP) minP = hero.points[k].v;
      if (hero.points[k].v > maxP) maxP = hero.points[k].v;
    }
    rangeLow = minP;
    rangeHigh = maxP;
  }

  // Show a compact 2 x 5 grid per page, with the full watchlist available by paging.
  var pageQuotes = quotes.slice(pageIndex * stocksPerPage, (pageIndex + 1) * stocksPerPage);
  var quoteRows: StockQuote[][] = [];
  for (var r = 0; r < pageQuotes.length; r += stocksPerRow) {
    quoteRows.push(pageQuotes.slice(r, r + stocksPerRow));
  }

  // Resolve hero marketCap (either from hero payload or matching cached watchlist quote)
  var heroMarketCap = hero && hero.marketCap && hero.marketCap > 0 ? hero.marketCap : 0;
  if (hero && heroMarketCap <= 0 && quotes.length > 0) {
    for (var m = 0; m < quotes.length; m++) {
      if (quotes[m].symbol === hero.symbol && quotes[m].marketCap && (quotes[m].marketCap as number) > 0) {
        heroMarketCap = quotes[m].marketCap as number;
        break;
      }
    }
  }

  return (
    <div
      class={
        isPositive
          ? 'stocks-slide stocks-mood-up'
          : 'stocks-slide stocks-mood-down'
      }
    >
      <div class="stocks-backdrop" aria-hidden="true">
        <div class="stocks-glow stocks-glow-up" />
        <div class="stocks-glow stocks-glow-down" />
      </div>

      <div class="dashboard-content stocks-content">
        {hero ? (
          <div class="stocks-hero-stage">
            <section class="stocks-hero-top">
              {props.controls ? (
                <div class="hero-top-center">{props.controls}</div>
              ) : null}

              <div class="stocks-hero-left">
                <div class="hero-location-row">
                  <span
                    class={
                      isStale
                        ? 'status-dot status-dot-stale'
                        : marketInfo && marketInfo.isOpen
                          ? 'status-dot'
                          : 'status-dot status-dot-closed'
                    }
                  />
                  <span class="hero-location-label">
                    {marketInfo ? marketInfo.label : 'Markets'}
                  </span>
                  {hero.marketTime ? (
                    <span class="stocks-updated-tag">
                      · {formatMarketTimestamp(hero.marketTime, props.timeFormat)}
                    </span>
                  ) : null}
                  {hero.exchange ? (
                    <span class="stocks-exchange-tag">
                      {formatExchangeName(hero.exchange)}
                    </span>
                  ) : null}
                  {earningsBadge ? (
                    <span
                      class={
                        earningsBadge.isSoon
                          ? 'stocks-earnings-tag stocks-earnings-soon'
                          : 'stocks-earnings-tag'
                      }
                    >
                      {earningsBadge.label}
                    </span>
                  ) : null}
                </div>

                <div class="stocks-title-row">
                  <StockLogo symbol={hero.symbol} label={hero.label} size="hero" />
                  <span class="stocks-hero-ticker">{hero.label}</span>
                  {hero.label !== hero.symbol ? (
                    <span class="stocks-hero-symbol-sub">{hero.symbol}</span>
                  ) : null}
                </div>
                <div class="stocks-hero-name">{hero.name}</div>
              </div>

              <div class="stocks-hero-right">
                <div class="stocks-hero-price">
                  {formatHeroValue(displayPrice, hero.format, hero.currency)}
                </div>
                <div
                  class={
                    props.cardMetric === 'mcap' && !scrubPoint
                      ? 'stocks-hero-change stocks-neutral'
                      : isDisplayPositive
                        ? 'stocks-hero-change stocks-up'
                        : 'stocks-hero-change stocks-down'
                  }
                >
                  {props.cardMetric === 'mcap' && !scrubPoint ? (
                    <span>{formatMarketCap(heroMarketCap, hero.currency)}</span>
                  ) : props.cardMetric === 'abs' ? (
                    <span>{formatStockDelta(displayChange, hero.format, hero.currency)}</span>
                  ) : (
                    <span>{formatStockPct(displayChangePct)}</span>
                  )}
                  <span class="stocks-hero-range-tag">
                    {scrubPoint
                      ? formatChartTooltipTime(scrubPoint.t, hero.range, props.timeFormat)
                      : props.cardMetric === 'mcap'
                        ? 'MKT CAP'
                        : showExtendedAsCurrent && hero.extendedLabel
                          ? hero.extendedLabel.toUpperCase()
                          : hero.range.toUpperCase()}
                  </span>
                </div>
                <div class="stocks-hero-meta">
                  {rangeHigh > 0 && rangeLow > 0 ? (
                    <span>
                      {hero.range.toUpperCase()} Low{' '}
                      <span class="stocks-meta-val">
                        {formatStockValue(rangeLow, hero.format, hero.currency)}
                      </span>
                      <span class="hero-meta-sep">·</span>
                      High{' '}
                      <span class="stocks-meta-val">
                        {formatStockValue(rangeHigh, hero.format, hero.currency)}
                      </span>
                    </span>
                  ) : null}
                  {heroMarketCap > 0 && props.cardMetric !== 'mcap' ? (
                    <span>
                      {rangeHigh > 0 && rangeLow > 0 ? (
                        <span class="hero-meta-sep">·</span>
                      ) : null}
                      Cap{' '}
                      <span class="stocks-meta-val">
                        {formatMarketCap(heroMarketCap, hero.currency)}
                      </span>
                    </span>
                  ) : null}
                  {hero.extendedPrice && hero.extendedPrice > 0 && hero.extendedLabel ? (
                    <span
                      class={
                        (hero.extendedChange || 0) >= 0
                          ? 'stocks-ext-pill stocks-ext-up'
                          : 'stocks-ext-pill stocks-ext-down'
                      }
                    >
                      {hero.extendedLabel === 'AH'
                        ? 'After Hours'
                        : hero.extendedLabel === 'PM'
                          ? 'Pre-Market'
                          : hero.extendedLabel}{' '}
                      {formatHeroValue(hero.extendedPrice, hero.format, hero.currency)}{' '}
                      ({formatStockPct(hero.extendedChangePct || 0)})
                    </span>
                  ) : null}
                </div>
              </div>
            </section>

            <section class="stocks-chart-card">
              <div class="stocks-range-bar" role="tablist" aria-label="Chart timeframe">
                {STOCK_RANGES.map(function (opt) {
                  var active = opt.id === selectedRange;
                  return (
                    <button
                      type="button"
                      role="tab"
                      key={opt.id}
                      aria-selected={active}
                      class={
                        active
                          ? 'range-btn range-btn-active'
                          : 'range-btn'
                      }
                      onClick={function () {
                        handleSelectRange(opt.id);
                      }}
                    >
                      {opt.label}
                    </button>
                  );
                })}
              </div>

              <StockChart
                points={hero.points}
                baseline={hero.baseline}
                format={hero.format}
                currency={hero.currency}
                range={hero.range}
                timeFormat={props.timeFormat}
                isPositive={isPositive}
                isLoading={isChartLoading}
                sessionStart={hero.sessionStart}
                regularStart={hero.regularStart}
                regularEnd={hero.regularEnd}
                sessionEnd={hero.sessionEnd}
                onScrub={setScrubPoint}
              />
            </section>
          </div>
        ) : (
          <div class="boot-state">
            {props.controls ? (
              <div class="hero-top-center stocks-boot-controls">{props.controls}</div>
            ) : null}
            <div class="boot-title">Markets</div>
            <div class="boot-sub">
              {loadError
                ? 'Unable to load market data (' + loadError + ')…'
                : 'Loading live quotes…'}
            </div>
          </div>
        )}

        {quotes.length > 1 && quoteRows.length > 0 ? (
          <div class="stocks-grid-controls" role="group" aria-label="Stock grid navigation">
            {pageCount > 1 ? (
              <>
                <button type="button" class="live-stream-pager-arrow" onClick={function () { navigatePage(-1); }} aria-label="Previous stock grid">‹</button>
                <span class="live-stream-group-number" aria-live="polite">{String(pageIndex + 1)} / {String(pageCount)}</span>
                <button type="button" class="live-stream-pager-arrow" onClick={function () { navigatePage(1); }} aria-label="Next stock grid">›</button>
              </>
            ) : null}
            <button type="button" class={autoRotate ? 'live-stream-control live-stream-control-active' : 'live-stream-control'} onClick={toggleAutoRotate} aria-pressed={autoRotate}>
              {autoRotate ? 'Pause rotation' : 'Auto-rotate'}
            </button>
          </div>
        ) : null}
        {quoteRows.length > 0 ? (
          <section
            class={isCardsLoading ? 'stocks-grid stocks-grid-loading' : 'stocks-grid'}
            aria-label="Stock watchlist"
            onTouchStart={handleGridTouchStart}
            onTouchEnd={handleGridTouchEnd}
            onClickCapture={handleGridClickCapture}
          >
            {quoteRows.map(function (row, rowIdx) {
              return (
                <div
                  key={rowIdx}
                  class={rowIdx === 0 ? 'stocks-row' : 'stocks-row stocks-row-next'}
                >
                  {row.map(function (q) {
                    return (
                      <StockCard
                        key={q.symbol}
                        quote={q}
                        metric={props.cardMetric}
                        range={selectedRange}
                        isSelected={q.symbol === selectedSymbol}
                        onSelect={handleSelectSymbol}
                      />
                    );
                  })}
                </div>
              );
            })}
          </section>
        ) : null}
      </div>
    </div>
  );
}
