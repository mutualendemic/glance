import { useEffect, useRef, useState } from 'preact/hooks';
import type { NewsFeed, NewsItem, NewsResponse } from '../types';
import { MONTHS_LONG, formatTimeAgo } from '../utils/time';
import { readStorageJSON, writeStorageJSON } from '../utils/storage';
import { QRCode } from './QRCode';
import { TopControls } from './TopControls';
import { translate } from '../utils/i18n';

export var NEWS_STORAGE_KEY = 'glance:lastNews:v6';
var NEWS_AUTO_ROTATE_KEY = 'glance:news-auto-rotate:v1';
var NEWS_ITEMS_PER_GRID_KEY = 'glance:news-items-per-grid:v1';
var NEWS_GRID_SIZE_OPTIONS = [4, 6, 8, 12];
var NEWS_POLL_MS = 15 * 60 * 1000;
var POPOVER_AUTO_CLOSE_MS = 90 * 1000;

// Column accent colors, cycled by feed position
var FEED_ACCENTS = ['#ff6600', '#38bdf8', '#818cf8', '#34d399'];

var CJK_RE = /[㐀-鿿]/;

interface NewsDashboardProps {
  isActive: boolean;
  preload?: boolean;
  nowMs: number;
  isRefreshing: boolean;
  isAnonymous?: boolean;
  rotationPaused?: boolean;
  onRefresh: () => void;
  onUnauthorized?: () => void;
}

// AI TL;DR for the item in the popover, from /api/summary (only when the
// server has a GEMINI_API_KEY; otherwise no TL;DR is shown at all)
interface Tldr {
  url: string;
  status: 'loading' | 'ok' | 'none';
  text?: string;
  reason?: string; // why there is no TL;DR (server error or HTTP status)
}

// What the QR popover shows for a tapped item
interface NewsDetail {
  feedName: string;
  accent: string;
  item: NewsItem;
}

function readCachedNews(): NewsResponse | null {
  var parsed = readStorageJSON<NewsResponse>(NEWS_STORAGE_KEY);
  if (parsed && parsed.feeds && parsed.feeds.length > 0) {
    return parsed;
  }
  return null;
}

function writeCachedNews(data: NewsResponse): void {
  writeStorageJSON(NEWS_STORAGE_KEY, data);
}

function formatHeaderDate(dateKey: string): string {
  var parts = (dateKey || '').split('-');
  if (parts.length !== 3) return '';
  var m = parseInt(parts[1], 10);
  var d = parseInt(parts[2], 10);
  if (!(m >= 1 && m <= 12) || !(d >= 1)) return '';
  return MONTHS_LONG[m - 1] + ' ' + String(d);
}

interface NewsFeedColumnProps {
  feed: NewsFeed;
  accent: string;
  nowMs: number;
  itemsPerPage: number;
  onSelect: (feed: NewsFeed, item: NewsItem, accent: string) => void;
}

function NewsFeedColumn(props: NewsFeedColumnProps) {
  var items = (props.feed.items || []).slice().sort(function (a, b) {
    var aTime = typeof a.publishedMs === 'number' ? a.publishedMs : 0;
    var bTime = typeof b.publishedMs === 'number' ? b.publishedMs : 0;
    return bTime - aTime;
  });
  var _pageState = useState(0);
  var pageIndex = _pageState[0];
  var setPageIndex = _pageState[1];
  var sliderRef = useRef<HTMLDivElement | null>(null);
  var pageCount = Math.max(1, Math.ceil(items.length / props.itemsPerPage));

  function goToPage(index: number) {
    var slider = sliderRef.current;
    var next = (index + pageCount) % pageCount;
    setPageIndex(next);
    if (slider) slider.scrollTo({ left: next * slider.clientWidth, behavior: 'smooth' });
  }

  useEffect(function () {
    setPageIndex(0);
    if (sliderRef.current) sliderRef.current.scrollTo({ left: 0 });
  }, [props.itemsPerPage, props.feed.url]);

  function renderItem(item: NewsItem, itemIdx: number) {
    return (
      <li
        key={String(itemIdx) + '-' + item.url}
        class={CJK_RE.test(item.title) ? 'news-item news-item-zh' : 'news-item'}
        role="button"
        tabIndex={0}
        onClick={function (event) {
          event.preventDefault();
          event.stopPropagation();
          props.onSelect(props.feed, item, props.accent);
        }}
        onKeyDown={function (event) {
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            props.onSelect(props.feed, item, props.accent);
          }
        }}
      >
        {item.imageUrl ? <img class="news-item-image" src={item.imageUrl} alt="" aria-hidden="true" /> : null}
        <div class="news-item-main">
          <div class="news-item-title" title={item.title}>{item.title}</div>
          {item.summary ? <div class="news-item-summary news-clamp-2">{item.summary}</div> : null}
          <div class="news-item-meta">
            {item.publishedMs ? <span>{formatTimeAgo(item.publishedMs, props.nowMs)}</span> : null}
            {item.source ? <span class="news-domain">{item.source}</span> : null}
          </div>
        </div>
      </li>
    );
  }

  return (
    <section class="news-card" aria-label={props.feed.name}>
      <div class="news-card-accent" style={{ backgroundColor: props.accent }} />
      <div class="news-card-head">
        <span class="news-badge" style={{ backgroundColor: props.accent }}>
          {(props.feed.name || '?').charAt(0).toUpperCase()}
        </span>
        <span class="news-card-title" title={props.feed.name}>{props.feed.name}</span>
      </div>
      {items.length === 0 ? (
        <div class="news-empty">{props.feed.error ? translate('Unavailable') + ' · ' + props.feed.error : translate('No items')}</div>
      ) : (
        <>
          <div
            ref={sliderRef}
            class="news-items-slider"
            aria-label={translate(props.feed.name) + ' ' + translate('story pages')}
            onScroll={function (event) {
              var slider = event.currentTarget as HTMLDivElement;
              if (slider.clientWidth > 0) setPageIndex(Math.round(slider.scrollLeft / slider.clientWidth));
            }}
          >
            <div class="news-items-track">
              {Array.from({ length: pageCount }).map(function (_unused, page) {
                var pageItems = items.slice(page * props.itemsPerPage, (page + 1) * props.itemsPerPage);
                return (
                  <div class="news-item-page" key={'page-' + String(page)} aria-label={'Stories page ' + String(page + 1)}>
                    <ol class={props.itemsPerPage >= 12 ? 'news-list-track news-list-track-ultra-dense' : props.itemsPerPage >= 8 ? 'news-list-track news-list-track-dense' : 'news-list-track'}>
                      {pageItems.map(function (item, itemIdx) { return renderItem(item, page * props.itemsPerPage + itemIdx); })}
                    </ol>
                  </div>
                );
              })}
            </div>
          </div>
          {pageCount > 1 ? (
            <div class="news-items-nav" aria-label="Navigate story pages">
              <button type="button" class="live-stream-pager-arrow" onClick={function () { goToPage(pageIndex - 1); }} aria-label={translate('Previous stories')}>‹</button>
              <span class="live-stream-group-number">{String(pageIndex + 1)} / {String(pageCount)}</span>
              <button type="button" class="live-stream-pager-arrow" onClick={function () { goToPage(pageIndex + 1); }} aria-label={translate('Next stories')}>›</button>
            </div>
          ) : null}
        </>
      )}
    </section>
  );
}

export function NewsDashboard(props: NewsDashboardProps) {
  var _dataState = useState<NewsResponse | null>(function () {
    return readCachedNews();
  });
  var data = _dataState[0];
  var setData = _dataState[1];

  var _errorState = useState<string | null>(null);
  var loadError = _errorState[0];
  var setLoadError = _errorState[1];

  var _detailState = useState<NewsDetail | null>(null);
  var detail = _detailState[0];
  var setDetail = _detailState[1];

  var _tldrState = useState<Tldr | null>(null);
  var tldr = _tldrState[0];
  var setTldr = _tldrState[1];
  var tldrCacheRef = useRef<{ [url: string]: Tldr }>({});

  var tldrEnabled = Boolean(data && data.tldr);

  // Fetch (or reuse) the TL;DR whenever a popover opens
  useEffect(
    function () {
      if (!detail || !tldrEnabled) {
        setTldr(null);
        return;
      }
      var url = detail.item.url;
      var cached = tldrCacheRef.current[url];
      if (cached) {
        setTldr(cached);
        return;
      }
      var cancelled = false;
      setTldr({ url: url, status: 'loading' });
      fetch('/api/summary?url=' + encodeURIComponent(url), { credentials: 'same-origin' })
        .then(function (resp) {
          // Error responses also carry a JSON {error}; keep it to explain the failure
          return resp.json().then(
            function (json: { tldr?: string; error?: string }) {
              return json;
            },
            function () {
              return { error: 'HTTP ' + String(resp.status) };
            }
          );
        })
        .then(function (json: { tldr?: string; error?: string }) {
          var result: Tldr = json.tldr
            ? { url: url, status: 'ok', text: json.tldr }
            : { url: url, status: 'none', reason: json.error || 'no summary returned' };
          tldrCacheRef.current[url] = result;
          if (!cancelled) setTldr(result);
        })
        .catch(function () {
          // Network failure: don't cache, so reopening the item retries
          if (!cancelled) setTldr({ url: url, status: 'none', reason: 'network error' });
        });
      return function () {
        cancelled = true;
      };
    },
    [detail, tldrEnabled]
  );

  var hasPreloadedRef = useRef<boolean>(false);
  var lastFetchMsRef = useRef<number>(0);
  var pollTimerRef = useRef<number | null>(null);

  function fetchNews() {
    return fetch('/api/news', { cache: 'no-cache', credentials: 'same-origin' })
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
      .then(function (json: NewsResponse | null) {
        if (!json) return json;
        lastFetchMsRef.current = Date.now();
        setData(json);
        setLoadError(null);
        writeCachedNews(json);
        return json;
      })
      .catch(function (err) {
        setLoadError(err && err.message ? String(err.message) : 'Network error');
        return null;
      });
  }

  // Quiet preload while inactive after boot
  useEffect(
    function () {
      if (!props.preload || props.isActive || hasPreloadedRef.current) return;
      hasPreloadedRef.current = true;
      fetchNews();
    },
    [props.preload, props.isActive]
  );

  // Fetch on visit + poll every 15 min while active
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
      function schedulePoll() {
        if (cancelled) return;
        if (pollTimerRef.current !== null) {
          window.clearTimeout(pollTimerRef.current);
        }
        pollTimerRef.current = window.setTimeout(function () {
          fetchNews().then(schedulePoll);
        }, NEWS_POLL_MS);
      }
      if (lastFetchMsRef.current > 0 && Date.now() - lastFetchMsRef.current < 5 * 60 * 1000) {
        schedulePoll();
      } else {
        fetchNews().then(schedulePoll);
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

  // Close the QR popover when leaving the slide, or after a while untouched
  useEffect(
    function () {
      if (!detail) return;
      if (!props.isActive) {
        setDetail(null);
        return;
      }
      var id = window.setTimeout(function () {
        setDetail(null);
      }, POPOVER_AUTO_CLOSE_MS);
      return function () {
        window.clearTimeout(id);
      };
    },
    [detail, props.isActive]
  );

  var anonymousDefaults: NewsFeed[] = props.isAnonymous ? [
    { name: 'Krebs on Security', url: 'https://krebsonsecurity.com/feed/', items: [] },
    { name: 'Quanta Magazine', url: 'https://www.quantamagazine.org/feed/', items: [] },
    { name: 'Simon Willison', url: 'https://simonwillison.net/atom/everything/', items: [] },
    { name: 'POLITICO Europe', url: 'https://www.politico.eu/feed/', items: [] },
    { name: 'Google News Portugal', url: 'https://news.google.com/rss/headlines/section/geo/Portugal?hl=pt-PT&gl=PT&ceid=PT:pt', items: [] },
    { name: 'Google News World', url: 'https://news.google.com/rss/headlines/section/topic/WORLD?hl=pt-PT&gl=PT&ceid=PT:pt', items: [] },
    { name: 'Bloomberg', url: 'https://feeds.bloomberg.com/markets/news.rss', items: [] },
  ] : [];
  var feeds: NewsFeed[] = props.isAnonymous
    ? (data ? data.feeds : anonymousDefaults)
    : (data ? data.feeds : []);
  var _feedPageState = useState(0);
  var feedPageIndex = _feedPageState[0];
  var setFeedPageIndex = _feedPageState[1];
  var feedPageIndexRef = useRef(0);
  var _gridSizeState = useState<number>(function () {
    var saved = readStorageJSON<number>(NEWS_ITEMS_PER_GRID_KEY);
    return saved !== null && NEWS_GRID_SIZE_OPTIONS.indexOf(saved) >= 0 ? saved : 4;
  });
  var itemsPerGrid = _gridSizeState[0];
  var setItemsPerGrid = _gridSizeState[1];
  var _feedRotationState = useState<boolean>(function () {
    return readStorageJSON<boolean>(NEWS_AUTO_ROTATE_KEY) === false;
  });
  var feedRotationPaused = _feedRotationState[0];
  var setFeedRotationPaused = _feedRotationState[1];
  useEffect(function () {
    if (feeds.length > 0 && feedPageIndex >= feeds.length) {
      var correctedIndex = feeds.length - 1;
      feedPageIndexRef.current = correctedIndex;
      setFeedPageIndex(correctedIndex);
    }
  }, [feeds.length, feedPageIndex]);
  useEffect(
    function () {
      if (!props.isActive || props.rotationPaused || feedRotationPaused || feeds.length < 2) return;
      var timer = window.setInterval(function () {
        var next = (feedPageIndexRef.current + 1) % feeds.length;
        feedPageIndexRef.current = next;
        setFeedPageIndex(next);
      }, 8000);
      return function () { window.clearInterval(timer); };
    },
    [props.isActive, props.rotationPaused, feedRotationPaused, feeds.length]
  );
  function navigateFeedPage(delta: number) {
    if (feeds.length < 2) return;
    var nextIndex = (feedPageIndex + delta + feeds.length) % feeds.length;
    feedPageIndexRef.current = nextIndex;
    setFeedPageIndex(nextIndex);
  }

  function selectFeedPage(index: number) {
    var nextIndex = Math.max(0, Math.min(feeds.length - 1, index));
    feedPageIndexRef.current = nextIndex;
    setFeedPageIndex(nextIndex);
  }

  function changeGridSize(value: number) {
    setItemsPerGrid(value);
    writeStorageJSON(NEWS_ITEMS_PER_GRID_KEY, value);
  }

  var nowMs = props.nowMs;
  var dateLabel = data ? formatHeaderDate(data.date) : '';
  var notConfigured = Boolean(data && !data.configured);

  return (
    <div class="news-slide">
      <div class="news-backdrop" aria-hidden="true" />

      <div class="dashboard-content news-content">
        <header class="news-header">
          <div class="news-header-left">
            <h1 class="news-title">{translate('Headlines')}</h1>
            {dateLabel ? <span class="news-date-tag">{dateLabel}</span> : null}
          </div>
          <div class="news-header-right">
            <TopControls
              isRefreshing={props.isRefreshing}
              showAnim={false}
              showUnits={false}
              onRefresh={props.onRefresh}
            />
            {data && data.fetchedAt ? (
              <span class="news-updated">
                {translate('Updated')} {formatTimeAgo(new Date(data.fetchedAt).getTime(), nowMs)}
              </span>
            ) : null}
          </div>
        </header>

        {(feeds.length > 0) ? (
          <>
            {feeds.length > 1 ? (
              <div class="news-feed-grid" aria-label="Select news feed">
                {feeds.map(function (feed, index) {
                  var accent = FEED_ACCENTS[index % FEED_ACCENTS.length];
                  return (
                    <button
                      type="button"
                      key={'feed-select-' + String(index) + '-' + feed.url}
                      class={index === feedPageIndex ? 'news-feed-grid-button live-stream-control live-stream-control-active' : 'news-feed-grid-button live-stream-control'}
                      style={{ '--feed-accent': accent } as any}
                      onClick={function () { selectFeedPage(index); }}
                      aria-label={translate('Show') + ' ' + feed.name}
                      aria-pressed={index === feedPageIndex}
                    >
                      <span class="news-feed-grid-dot" style={{ backgroundColor: accent }} />
                      <span title={feed.name}>{feed.name}</span>
                    </button>
                  );
                })}
              </div>
            ) : null}
            <div class="news-control-bar" aria-label="News controls">
            <label class="news-grid-size-control live-stream-quality">
              <span>{translate('Items')}</span>
              <select
                class="news-grid-size-select"
                value={String(itemsPerGrid)}
                onChange={function (event) { changeGridSize(parseInt((event.currentTarget as HTMLSelectElement).value, 10)); }}
                aria-label="Items per news grid page"
              >
                {NEWS_GRID_SIZE_OPTIONS.map(function (count) { return <option value={String(count)}>{String(count)}</option>; })}
              </select>
            </label>
            {feeds.length > 1 ? (
              <button
                type="button"
                class={feedRotationPaused ? 'live-stream-control' : 'live-stream-control live-stream-control-active'}
                onClick={function () {
                  var paused = !feedRotationPaused;
                  setFeedRotationPaused(paused);
                  writeStorageJSON(NEWS_AUTO_ROTATE_KEY, !paused);
                }}
                aria-label={feedRotationPaused ? translate('Auto-rotate feeds') : translate('Pause feed rotation')}
                title={feedRotationPaused ? translate('Auto-rotate feeds') : translate('Pause feed rotation')}
                aria-pressed={!feedRotationPaused}
              >
                {feedRotationPaused ? translate('Auto-rotate') : translate('Pause rotation')}
              </button>
            ) : null}
            </div>
          </>
        ) : null}

        {notConfigured ? (
          <div class="news-setup">
            <div class="news-setup-title">{translate('No news feeds configured')}</div>
            <div class="news-setup-hint">
              {translate('Set NEWS_FEEDS in Vercel Env Vars or .env.local to a JSON list of RSS feeds.')}
            </div>
          </div>
        ) : feeds.length === 0 ? (
          <div class="news-setup">
            <div class="news-setup-hint">{loadError ? translate('Unavailable') + ' · ' + loadError : translate('Loading…')}</div>
          </div>
        ) : (
          <div class="news-grid" aria-label={translate('News feed')}>
            {feeds[feedPageIndex] ? (
              <NewsFeedColumn
                key={'feed-' + String(feedPageIndex) + '-' + feeds[feedPageIndex].url}
                feed={feeds[feedPageIndex]}
                accent={FEED_ACCENTS[feedPageIndex % FEED_ACCENTS.length]}
                nowMs={nowMs}
                itemsPerPage={itemsPerGrid}
                onSelect={function (selectedFeed, item, selectedAccent) {
                  setDetail({ feedName: selectedFeed.name, accent: selectedAccent, item: item });
                }}
              />
            ) : null}
          </div>
        )}
      </div>

      {detail ? (
        <div
          class="news-popover-backdrop"
          onClick={function () {
            setDetail(null);
          }}
        >
          <div
            class="news-popover"
            style={{ borderTopColor: detail.accent }}
            role="dialog"
            aria-label={detail.item.title}
            onClick={function (ev) {
              ev.stopPropagation();
            }}
          >
            <div class="news-popover-text">
              <div class="news-popover-source">{detail.feedName}</div>
              {/* Tapping the title opens the article in Safari / the default browser */}
              <a
                class="news-popover-title"
                href={detail.item.url}
                target="_blank"
                rel="noopener noreferrer"
              >
                {detail.item.title}
                <span class="news-popover-title-arrow" aria-hidden="true">
                  {' '}
                  ↗
                </span>
              </a>
              {/* The feed's own summary always shows; the AI TL;DR goes below it */}
              {detail.item.summary ? (
                <div class="news-popover-body">{detail.item.summary}</div>
              ) : null}
              {tldr && tldr.url === detail.item.url && tldr.status === 'ok' ? (
                <div class="news-tldr">
                  <div class="news-tldr-label">
                    TL;DR<span class="news-tldr-kind">{translate('AI summary')}</span>
                  </div>
                  <div class="news-popover-body">{tldr.text}</div>
                </div>
              ) : tldr && tldr.url === detail.item.url && tldr.status === 'loading' ? (
                <div class="news-tldr news-tldr-loading" aria-live="polite">
                  <div class="news-tldr-label">
                    TL;DR
                    <span class="news-tldr-kind">
                      <span class="news-tldr-spark" aria-hidden="true">✦</span>
                      {translate('Generating AI summary…')}
                    </span>
                  </div>
                  <div class="news-tldr-skeleton" aria-hidden="true">
                    <span />
                    <span />
                    <span />
                  </div>
                </div>
              ) : tldr && tldr.url === detail.item.url && tldr.status === 'none' ? (
                <div class="news-tldr-unavailable">
                  {translate('AI summary unavailable')}{tldr.reason ? ' · ' + translate(tldr.reason) : ''}
                </div>
              ) : null}
              <div class="news-popover-meta">
                {(detail.item.source || '') +
                  (detail.item.source && detail.item.publishedMs ? ' · ' : '') +
                  (detail.item.publishedMs ? formatTimeAgo(detail.item.publishedMs, nowMs) : '')}
              </div>
            </div>
            <div class="news-popover-qr">
              <QRCode
                value={detail.item.url}
                size={184}
                logoText={(detail.feedName || '?').charAt(0).toUpperCase()}
                logoColor={detail.accent}
              />
              <div class="news-popover-hint">{translate('Scan to open on your phone')}</div>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
