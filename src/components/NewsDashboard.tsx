import { useEffect, useRef, useState } from 'preact/hooks';
import type { NewsFeed, NewsItem, NewsResponse } from '../types';
import { MONTHS_LONG, formatTimeAgo } from '../utils/time';
import { readStorageJSON, writeStorageJSON } from '../utils/storage';
import { TopControls } from './TopControls';
import { translate } from '../utils/i18n';

export var NEWS_STORAGE_KEY = 'glance:lastNews:v11';
var NEWS_AUTO_ROTATE_KEY = 'glance:news-auto-rotate:v1';
var NEWS_ITEMS_PER_GRID_KEY = 'glance:news-items-per-grid:v3';
var NEWS_GRID_SIZE_OPTIONS = [4, 6, 8, 12];
var NEWS_POLL_MS = 15 * 60 * 1000;

// Column accent colors, cycled by feed position
var FEED_ACCENTS = ['#ff6600', '#38bdf8', '#818cf8', '#34d399'];

var CJK_RE = /[㐀-鿿]/;

interface NewsDashboardProps {
  isActive: boolean;
  preload?: boolean;
  nowMs: number;
  isRefreshing: boolean;
  isAnonymous?: boolean;
  rotationActivation?: number;
  rotationPaused?: boolean;
  onRefresh: () => void;
  onUnauthorized?: () => void;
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
  onPreviousFeed: () => void;
  onNextFeed: () => void;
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
  var touchStartRef = useRef<{ x: number; y: number } | null>(null);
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
        key={String(itemIdx) + '-' + item.title}
        class={CJK_RE.test(item.title) ? 'news-item news-item-zh' : 'news-item'}
        role="button"
        tabIndex={0}
        onClick={function (event) {
          event.preventDefault();
          event.stopPropagation();
          window.open(item.url, '_blank', 'noopener,noreferrer');
        }}
        onKeyDown={function (event) {
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            window.open(item.url, '_blank', 'noopener,noreferrer');
          }
        }}
      >
        {item.imageUrl ? <img class="news-item-image" src={item.imageUrl} alt="" aria-hidden="true" /> : null}
        <div class="news-item-main">
          <div class="news-item-title" title={item.title}>{item.title}</div>
          {item.summary ? <div class="news-item-summary news-clamp-2">{item.summary}</div> : null}
          <div class="news-item-meta">
            {item.publishedMs ? <span>{formatTimeAgo(item.publishedMs, props.nowMs)}</span> : null}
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
            onTouchStart={function (event) {
              var touch = event.touches[0];
              if (touch) touchStartRef.current = { x: touch.clientX, y: touch.clientY };
            }}
            onTouchEnd={function (event) {
              var start = touchStartRef.current;
              touchStartRef.current = null;
              var touch = event.changedTouches[0];
              var slider = sliderRef.current;
              if (!start || !touch || !slider || slider.clientWidth <= 0) return;
              var deltaX = touch.clientX - start.x;
              var deltaY = touch.clientY - start.y;
              var currentPage = Math.round(slider.scrollLeft / slider.clientWidth);
              if (Math.abs(deltaX) <= 50 || Math.abs(deltaX) <= Math.abs(deltaY)) return;
              if (deltaX < 0 && currentPage >= pageCount - 1) props.onNextFeed();
              else if (deltaX > 0 && currentPage <= 0) props.onPreviousFeed();
            }}
          >
            <div class="news-items-track">
              {Array.from({ length: pageCount }).map(function (_unused, page) {
                var pageItems = items.slice(page * props.itemsPerPage, (page + 1) * props.itemsPerPage);
                return (
                  <div class="news-item-page" key={'page-' + String(page)} aria-label={'Stories page ' + String(page + 1)}>
                    <ol class={props.itemsPerPage === 12 ? 'news-list-track news-list-track-ultra-dense' : props.itemsPerPage >= 8 ? 'news-list-track news-list-track-dense' : props.itemsPerPage === 6 ? 'news-list-track news-list-track-balanced' : props.itemsPerPage === 4 ? 'news-list-track news-list-track-compact' : 'news-list-track'}>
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

  var anonymousDefaults: NewsFeed[] = props.isAnonymous ? [
    { name: 'Hacker News', url: 'https://hnrss.org/frontpage', items: [] },
    { name: 'Google News Portugal', url: 'https://news.google.com/rss/headlines/section/geo/Portugal?hl=pt-PT&gl=PT&ceid=PT:pt', items: [] },
    { name: 'Google News World', url: 'https://news.google.com/rss/headlines/section/topic/WORLD?hl=pt-PT&gl=PT&ceid=PT:pt', items: [] },
    { name: 'Krebs on Security', url: 'https://krebsonsecurity.com/feed/', items: [] },
    { name: 'Quanta Magazine', url: 'https://www.quantamagazine.org/feed/', items: [] },
    { name: 'Simon Willison', url: 'https://simonwillison.net/atom/everything/', items: [] },
    { name: 'POLITICO Europe', url: 'https://www.politico.eu/feed/', items: [] },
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
  var _feedRotationState = useState<boolean>(true);
  var feedRotationPaused = _feedRotationState[0];
  var setFeedRotationPaused = _feedRotationState[1];
  useEffect(function () {
    if (props.rotationActivation && props.rotationActivation > 0) {
      setFeedRotationPaused(false);
      writeStorageJSON(NEWS_AUTO_ROTATE_KEY, false);
    }
  }, [props.rotationActivation]);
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
                onPreviousFeed={function () { navigateFeedPage(-1); }}
                onNextFeed={function () { navigateFeedPage(1); }}
              />
            ) : null}
          </div>
        )}
      </div>

    </div>
  );
}
