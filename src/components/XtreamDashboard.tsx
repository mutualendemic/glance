import { useEffect, useRef, useState } from 'preact/hooks';
import type Hls from 'hls.js';
import { readStorageJSON, writeStorageJSON } from '../utils/storage';
import { detectLanguage, translate } from '../utils/i18n';

var XTREAM_EPG_CACHE_KEY = 'glance-xtream-epg-v1';
var XTREAM_EPG_CACHE_TTL_MS = 30 * 60 * 1000;
var XTREAM_EPG_CACHE_MAX_AGE_MS = 7 * 24 * 60 * 60 * 1000;
var XTREAM_EPG_CACHE_MAX_ENTRIES = 1800;

var XTREAM_API_URL = '/api/xtream';

interface XtreamDashboardProps {
  isActive: boolean;
  onUnauthorized?: () => void;
}

interface XtreamCategory {
  categoryId: string;
  categoryName: string;
}

interface XtreamChannel {
  streamId: string;
  name: string;
  icon?: string;
  epgChannelId?: string;
  categoryId?: string;
  number?: string;
  streamUrl: string;
  streamFormat?: 'ts' | 'm3u8';
}

interface XtreamSourceStatus { id: string; name: string; enabled: boolean; configured: boolean; categoriesConfigured?: boolean; categoryIds?: string[]; }
type XtreamView = 'categories' | 'channels' | 'detail' | 'manage';
type XtreamPreviewControls = { start: () => void; stop: () => Promise<void> };
var XTREAM_TILE_COUNT_KEY = 'glance-xtream-tile-count-v1';

interface XtreamProgram {
  title: string;
  description?: string;
  start?: string;
  end?: string;
  startTimestamp?: string;
  stopTimestamp?: string;
}

interface XtreamEpgCacheEntry {
  fetchedAt: number;
  programs: XtreamProgram[];
}

type XtreamEpgCache = Record<string, XtreamEpgCacheEntry>;

function xtreamEpgCacheKey(sourceID: string): string {
  return XTREAM_EPG_CACHE_KEY + ':' + (sourceID || 'server');
}

function readXtreamEpgCache(sourceID: string): XtreamEpgCache {
  var stored = readStorageJSON<XtreamEpgCache>(xtreamEpgCacheKey(sourceID));
  if (!stored || typeof stored !== 'object' || Array.isArray(stored)) return {};
  var saved = stored;
  var cache: XtreamEpgCache = {};
  var now = Date.now();
  Object.keys(saved).forEach(function (streamId) {
    var entry = saved[streamId];
    if (!entry || !Number.isFinite(entry.fetchedAt) || now - entry.fetchedAt > XTREAM_EPG_CACHE_MAX_AGE_MS || !Array.isArray(entry.programs)) return;
    cache[streamId] = { fetchedAt: entry.fetchedAt, programs: compactEpgPrograms(entry.programs) };
  });
  return trimXtreamEpgCache(cache);
}

function trimXtreamEpgCache(cache: XtreamEpgCache): XtreamEpgCache {
  var streamIds = Object.keys(cache);
  if (streamIds.length <= XTREAM_EPG_CACHE_MAX_ENTRIES) return cache;
  streamIds.sort(function (a, b) { return cache[b].fetchedAt - cache[a].fetchedAt; });
  var trimmed: XtreamEpgCache = {};
  streamIds.slice(0, XTREAM_EPG_CACHE_MAX_ENTRIES).forEach(function (streamId) {
    trimmed[streamId] = cache[streamId];
  });
  return trimmed;
}

function compactEpgPrograms(programs: XtreamProgram[]): XtreamProgram[] {
  return programs.slice(0, 80).filter(function (program) {
    return Boolean(program && typeof program === 'object');
  }).map(function (program, index) {
    return {
      title: String(program.title || '').slice(0, 120),
      description: program.description ? String(program.description).slice(0, 240) : undefined,
      start: typeof program.start === 'string' ? program.start : undefined,
      end: typeof program.end === 'string' ? program.end : undefined,
      startTimestamp: typeof program.startTimestamp === 'string' ? program.startTimestamp : undefined,
      stopTimestamp: typeof program.stopTimestamp === 'string' ? program.stopTimestamp : undefined,
    };
  });
}

function programTimestamp(program: XtreamProgram, start: boolean): number {
  var timestamp = start ? program.startTimestamp : program.stopTimestamp;
  if (timestamp) {
    var parsedTimestamp = Number(timestamp);
    if (Number.isFinite(parsedTimestamp)) return parsedTimestamp > 1000000000000 ? parsedTimestamp : parsedTimestamp * 1000;
  }
  var raw = start ? program.start : program.end;
  if (!raw) return 0;
  var parsedDate = Date.parse(raw.indexOf('T') >= 0 ? raw : raw.replace(' ', 'T'));
  return Number.isFinite(parsedDate) ? parsedDate : 0;
}

function formatProgramTime(timestamp: number): string {
  if (!timestamp) return '—';
  return new Intl.DateTimeFormat(detectLanguage(), { hour: '2-digit', minute: '2-digit' }).format(new Date(timestamp));
}

function findCurrentProgram(programs: XtreamProgram[], now: number): XtreamProgram | undefined {
  return programs.find(function (program) {
    var start = programTimestamp(program, true);
    var end = programTimestamp(program, false);
    return start > 0 && end > start && now >= start && now < end;
  });
}

// Providers return channel names with accented/symbol characters that break grid previews.
var previewSafeChannelName = /^[A-Za-z0-9 .,:;!?'"&()+\-_/|#]*$/;
function channelNameAllowsPreview(name: string): boolean {
  return previewSafeChannelName.test(name);
}

function XtreamChannelPreview(props: {
  channel: XtreamChannel;
  programTitle?: string;
  snapshot?: string;
  alreadyAttempted: boolean;
  failureMessage?: string;
  onSelect: () => void;
  onSnapshot: (streamId: string, image: string) => void;
  onPreviewComplete: (streamId: string, failure?: string) => void;
  registerPreview: (streamId: string, controls: XtreamPreviewControls | null) => void;
}) {
  var videoRef = useRef<HTMLVideoElement>(null);
  var _statusState = useState(translate('Connecting…'));
  var status = _statusState[0];
  var setStatus = _statusState[1];
  var _failedState = useState(false);
  var failed = _failedState[0];
  var setFailed = _failedState[1];

  useEffect(function () {
    if (props.snapshot) { setStatus(''); return; }
    if (props.alreadyAttempted) { setFailed(Boolean(props.failureMessage)); setStatus(props.failureMessage ? translate(props.failureMessage) : translate('Preview already captured')); return; }
    var video = videoRef.current;
    if (!video) return;
    var activeVideo = video;
    var cancelled = false;
    var started = false;
    var finished = false;
    var stopped = false;
    var startedAt = 0;
    var hls: Hls | null = null;
    var mpegtsPlayer: any = null;
    var captureTimer: number | null = null;
    var watchdogTimer: number | null = null;

    function stopPreview(): Promise<void> {
      if (stopped) return Promise.resolve();
      stopped = true;
      cancelled = true;
      if (captureTimer !== null) window.clearTimeout(captureTimer);
      if (watchdogTimer !== null) window.clearTimeout(watchdogTimer);
      var pipExit = document.pictureInPictureElement === activeVideo
        ? document.exitPictureInPicture().catch(function () {})
        : Promise.resolve();
      activeVideo.removeEventListener('playing', onPlaying);
      activeVideo.removeEventListener('error', onMediaError);
      if (hls) { hls.stopLoad(); hls.destroy(); hls = null; }
      if (mpegtsPlayer) {
        mpegtsPlayer.pause();
        mpegtsPlayer.unload();
        mpegtsPlayer.detachMediaElement();
        mpegtsPlayer.destroy();
        mpegtsPlayer = null;
      }
      activeVideo.pause();
      activeVideo.removeAttribute('src');
      activeVideo.load();
      return pipExit;
    }

    function completePreview(failure?: string, image?: string) {
      if (finished) return;
      finished = true;
      if (captureTimer !== null) window.clearTimeout(captureTimer);
      if (watchdogTimer !== null) window.clearTimeout(watchdogTimer);
      if (image) props.onSnapshot(props.channel.streamId, image);
      if (failure) { setFailed(true); setStatus(failure); }
      stopPreview().then(function () {
        props.onPreviewComplete(props.channel.streamId, failure);
      });
    }

    function captureFrame() {
      if (cancelled || finished) return;
      if (activeVideo.readyState >= 2 && activeVideo.videoWidth > 0 && activeVideo.videoHeight > 0) {
        var scale = Math.min(1, 480 / activeVideo.videoWidth);
        var canvas = document.createElement('canvas');
        canvas.width = Math.max(1, Math.round(activeVideo.videoWidth * scale));
        canvas.height = Math.max(1, Math.round(activeVideo.videoHeight * scale));
        try {
          var context = canvas.getContext('2d');
          if (!context) throw new Error(translate('Canvas is unavailable'));
          activeVideo.pause();
          if (hls) hls.stopLoad();
          if (mpegtsPlayer) mpegtsPlayer.pause();
          context.drawImage(activeVideo, 0, 0, canvas.width, canvas.height);
          completePreview(undefined, canvas.toDataURL('image/jpeg', 0.72));
        } catch (_error) {
          completePreview(translate('Snapshot blocked by provider CORS'));
        }
        return;
      }
      if (Date.now() - startedAt >= 8000) {
        completePreview(translate('No preview frame received'));
        return;
      }
      captureTimer = window.setTimeout(captureFrame, 120);
    }

    function onPlaying() {
      if (cancelled || finished || captureTimer !== null) return;
      setStatus(translate('Capturing…'));
      var frameCallbackVideo = activeVideo as HTMLVideoElement & { requestVideoFrameCallback?: (callback: () => void) => number };
      if (typeof frameCallbackVideo.requestVideoFrameCallback === 'function') {
        // Grab the first presented frame instead of waiting on a fixed delay.
        frameCallbackVideo.requestVideoFrameCallback(function () { captureFrame(); });
        return;
      }
      captureTimer = window.setTimeout(captureFrame, 120);
    }

    function onMediaError() { completePreview(translate('Preview unavailable')); }

    function startPreview() {
      if (started || cancelled || finished) return;
      started = true;
      startedAt = Date.now();
      setFailed(false);
      setStatus(translate('Loading one frame…'));
      activeVideo.crossOrigin = 'anonymous';
      activeVideo.muted = true;
      activeVideo.autoplay = true;
      activeVideo.playsInline = true;
      activeVideo.addEventListener('playing', onPlaying);
      activeVideo.addEventListener('error', onMediaError);
      watchdogTimer = window.setTimeout(function () { completePreview(translate('No preview frame received')); }, 8000);
      // Start probing for a decodable frame right away instead of waiting for the playing event.
      captureTimer = window.setTimeout(captureFrame, 400);

      if (props.channel.streamFormat === 'ts') {
        import('mpegts.js').then(function (module) {
          if (cancelled) return;
          var runtime = module.default;
          if (!runtime.isSupported()) { completePreview(translate('Preview unsupported')); return; }
          mpegtsPlayer = runtime.createPlayer({ type: 'mpegts', isLive: true, url: props.channel.streamUrl, cors: true }, { enableWorker: false, enableStashBuffer: true, stashInitialSize: 384 * 1024, liveBufferLatencyChasing: true });
          mpegtsPlayer.on(runtime.Events.ERROR, function () { if (!cancelled) completePreview(translate('Preview unavailable')); });
          mpegtsPlayer.attachMediaElement(activeVideo);
          mpegtsPlayer.load();
          var playResult = mpegtsPlayer.play();
          if (playResult && typeof playResult.catch === 'function') playResult.catch(function () { if (!cancelled) completePreview(translate('Preview could not start')); });
        }).catch(function () { if (!cancelled) completePreview(translate('Preview unavailable')); });
        return;
      }

      import('hls.js').then(function (module) {
        if (cancelled) return;
        var runtime = module.default;
        if (runtime.isSupported()) {
          hls = new runtime({ lowLatencyMode: false, maxBufferLength: 10 });
          hls.loadSource(props.channel.streamUrl);
          hls.attachMedia(activeVideo);
          hls.on(runtime.Events.ERROR, function (_event, data) {
            if (!cancelled && data.fatal) completePreview(data.response && data.response.code ? translate('Preview unavailable') + ' (HTTP ' + data.response.code + ')' : translate('Preview unavailable'));
          });
          hls.on(runtime.Events.MANIFEST_PARSED, function () {
            activeVideo.play().catch(function () { if (!cancelled) completePreview(translate('Preview could not start')); });
          });
        } else if (activeVideo.canPlayType('application/vnd.apple.mpegurl')) {
          activeVideo.src = props.channel.streamUrl;
          activeVideo.play().catch(function () { if (!cancelled) completePreview(translate('Preview could not start')); });
        } else {
          completePreview(translate('Preview unsupported'));
        }
      }).catch(function () { if (!cancelled) completePreview(translate('Preview unavailable')); });
    }

    props.registerPreview(props.channel.streamId, { start: startPreview, stop: stopPreview });
    return function () {
      props.registerPreview(props.channel.streamId, null);
      finished = true;
      stopPreview();
    };
  }, [props.channel.streamUrl, props.channel.streamFormat]);

  function selectChannel() { props.onSelect(); }
  function selectOnKey(event: KeyboardEvent) {
    if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); selectChannel(); }
  }

  return <article class="xtream-channel-tile" role="button" tabIndex={0} onClick={selectChannel} onKeyDown={selectOnKey} aria-label={translate('Play') + ' ' + props.channel.name}>
    <div class="xtream-channel-preview">
      <video ref={videoRef} muted playsInline autoplay preload="auto" />
      {props.snapshot ? <img class="xtream-channel-snapshot" src={props.snapshot} alt="" decoding="async" /> : null}
      {!props.snapshot && status ? <span class="xtream-preview-status">{failed ? null : <span class="xtream-tile-spinner" aria-hidden="true" />}{status}</span> : null}
    </div>
    <div class="xtream-channel-tile-info"><strong>{props.channel.name}</strong><small>{props.programTitle || translate('Programme guide loading…')}</small></div>
  </article>;
}

export function XtreamDashboard(props: XtreamDashboardProps) {
  var _configuredState = useState<boolean | null>(null);
  var configured = _configuredState[0];
  var setConfigured = _configuredState[1];
  var _sourceListState = useState<XtreamSourceStatus[]>([]);
  var sources = _sourceListState[0];
  var setSources = _sourceListState[1];
  var _sourceState = useState('');
  var selectedSource = _sourceState[0];
  var setSelectedSource = _sourceState[1];
  var _viewState = useState<XtreamView>('categories');
  var view = _viewState[0];
  var setView = _viewState[1];
  var _gridPlayerOpenState = useState(false);
  var gridPlayerOpen = _gridPlayerOpenState[0];
  var setGridPlayerOpen = _gridPlayerOpenState[1];
  var _previewGridEpochState = useState(0);
  var previewGridEpoch = _previewGridEpochState[0];
  var setPreviewGridEpoch = _previewGridEpochState[1];
  var _pageState = useState(0);
  var page = _pageState[0];
  var setPage = _pageState[1];
  var _tileCountState = useState<number>(function () {
    var saved = readStorageJSON<number>(XTREAM_TILE_COUNT_KEY);
    return saved === 4 || saved === 8 || saved === 12 || saved === 16 || saved === 20 ? saved : 8;
  });
  var tileCount = _tileCountState[0];
  var setTileCount = _tileCountState[1];
  var _draftCategoryState = useState<string[]>([]);
  var draftCategoryIDs = _draftCategoryState[0];
  var setDraftCategoryIDs = _draftCategoryState[1];
  var _savingCategoriesState = useState(false);
  var savingCategories = _savingCategoriesState[0];
  var setSavingCategories = _savingCategoriesState[1];
  var swipeStartRef = useRef<{ x: number; y: number } | null>(null);
  var _categoriesState = useState<XtreamCategory[]>([]);
  var categories = _categoriesState[0];
  var setCategories = _categoriesState[1];
  var _channelsState = useState<XtreamChannel[]>([]);
  var channels = _channelsState[0];
  var setChannels = _channelsState[1];
  var _channelsCategoryState = useState('');
  var channelsCategoryId = _channelsCategoryState[0];
  var setChannelsCategoryId = _channelsCategoryState[1];
  var _categoryState = useState('');
  var categoryId = _categoryState[0];
  var setCategoryId = _categoryState[1];
  var _selectedState = useState('');
  var selectedStreamId = _selectedState[0];
  var setSelectedStreamId = _selectedState[1];
  var _epgCacheState = useState<XtreamEpgCache>({});
  var epgCache = _epgCacheState[0];
  var setEpgCache = _epgCacheState[1];
  var _epgProgressState = useState({ done: 0, total: 0 });
  var epgProgress = _epgProgressState[0];
  var setEpgProgress = _epgProgressState[1];
  var _epgRefreshState = useState(0);
  var epgRefreshToken = _epgRefreshState[0];
  var setEpgRefreshToken = _epgRefreshState[1];
  var _clockState = useState(Date.now());
  var nowMs = _clockState[0];
  var setNowMs = _clockState[1];
  var _searchState = useState('');
  var search = _searchState[0];
  var setSearch = _searchState[1];
  var _loadingState = useState(false);
  var loading = _loadingState[0];
  var setLoading = _loadingState[1];
  var _epgLoadingState = useState(false);
  var epgLoading = _epgLoadingState[0];
  var setEpgLoading = _epgLoadingState[1];
  var _fullGuideLoadingState = useState(false);
  var fullGuideLoading = _fullGuideLoadingState[0];
  var setFullGuideLoading = _fullGuideLoadingState[1];
  var _messageState = useState('');
  var message = _messageState[0];
  var setMessage = _messageState[1];
  var _videoStatusState = useState(translate('Choose a channel'));
  var videoStatus = _videoStatusState[0];
  var setVideoStatus = _videoStatusState[1];
  var _mutedState = useState(true);
  var muted = _mutedState[0];
  var setMuted = _mutedState[1];
  var _playbackReadyState = useState(false);
  var playbackReady = _playbackReadyState[0];
  var setPlaybackReady = _playbackReadyState[1];
  var _playbackAttemptState = useState(0);
  var playbackAttempt = _playbackAttemptState[0];
  var setPlaybackAttempt = _playbackAttemptState[1];
  var _playbackRequestState = useState(0);
  var playbackRequest = _playbackRequestState[0];
  var setPlaybackRequest = _playbackRequestState[1];
  var videoRef = useRef<HTMLVideoElement>(null);
  var previewControlsRef = useRef<Record<string, XtreamPreviewControls>>({});
  var attemptedPreviewRef = useRef<Record<string, boolean>>({});
  var previewSnapshotsRef = useRef<Record<string, string>>({});
  var previewFailuresRef = useRef<Record<string, string>>({});
  var _previewSnapshotsState = useState<Record<string, string>>({});
  var previewSnapshots = _previewSnapshotsState[0];
  var setPreviewSnapshots = _previewSnapshotsState[1];
  var _previewFailuresState = useState<Record<string, string>>({});
  var previewFailures = _previewFailuresState[0];
  var setPreviewFailures = _previewFailuresState[1];
  var _settledPreviewsState = useState<Record<string, boolean>>({});
  var settledPreviews = _settledPreviewsState[0];
  var setSettledPreviews = _settledPreviewsState[1];
  var openingChannelRef = useRef(false);
  var previewQueueRef = useRef<string[]>([]);
  var activePreviewIdRef = useRef('');
  var pumpTimerRef = useRef<number | null>(null);
  var playbackRetryCountRef = useRef(0);
  var fullEpgFetchedRef = useRef<Record<string, boolean>>({});
  var categoriesPageRef = useRef(0);

  // Defer the pump so a whole batch of unmounts/mounts settles before the next tile starts.
  function schedulePumpPreview() {
    if (pumpTimerRef.current !== null) return;
    pumpTimerRef.current = window.setTimeout(function () {
      pumpTimerRef.current = null;
      pumpPreview();
    }, 0);
  }

  // Start the next queued tile only when no other preview is currently running.
  function pumpPreview() {
    if (openingChannelRef.current || activePreviewIdRef.current) return;
    while (previewQueueRef.current.length > 0) {
      var nextId = previewQueueRef.current.shift() as string;
      var nextControls = previewControlsRef.current[nextId];
      if (!nextControls) continue;
      if (attemptedPreviewRef.current[nextId] || previewSnapshotsRef.current[nextId]) continue;
      attemptedPreviewRef.current[nextId] = true;
      activePreviewIdRef.current = nextId;
      nextControls.start();
      return;
    }
  }

  // Interrupted (not failed, not captured) previews can be retried on the next visit.
  function releaseInterruptedPreview(streamId: string) {
    delete attemptedPreviewRef.current[streamId];
    setSettledPreviews(function (current) {
      if (!current[streamId]) return current;
      var next = Object.assign({}, current);
      delete next[streamId];
      return next;
    });
  }

  function markInterruptedPreviewsForRetry() {
    var interrupted = Object.keys(previewControlsRef.current).filter(function (streamId) {
      return !previewSnapshotsRef.current[streamId] && !previewFailuresRef.current[streamId];
    });
    if (interrupted.length === 0) return;
    interrupted.forEach(function (streamId) { delete attemptedPreviewRef.current[streamId]; });
    setSettledPreviews(function (current) {
      var next = Object.assign({}, current);
      interrupted.forEach(function (streamId) { delete next[streamId]; });
      return next;
    });
  }

  function registerPreview(streamId: string, controls: XtreamPreviewControls | null) {
    if (controls) {
      // A selected channel owns the player now; never start/register another grid preview.
      if (openingChannelRef.current) {
        controls.stop().catch(function () {});
        return;
      }
      previewControlsRef.current[streamId] = controls;
      if (!attemptedPreviewRef.current[streamId] && !previewSnapshotsRef.current[streamId]) {
        if (previewQueueRef.current.indexOf(streamId) < 0) previewQueueRef.current.push(streamId);
        pumpPreview();
      }
      return;
    }
    delete previewControlsRef.current[streamId];
    var queuedIndex = previewQueueRef.current.indexOf(streamId);
    if (queuedIndex >= 0) previewQueueRef.current.splice(queuedIndex, 1);
    var wasActive = activePreviewIdRef.current === streamId;
    if (wasActive) activePreviewIdRef.current = '';
    // Leaving the grid mid-preview is not a result; retry it on the next visit.
    if (!previewSnapshotsRef.current[streamId] && !previewFailuresRef.current[streamId]) {
      releaseInterruptedPreview(streamId);
    }
    if (wasActive) schedulePumpPreview();
  }

  function markPreviewSettled(streamId: string) {
    setSettledPreviews(function (current) {
      if (current[streamId]) return current;
      var next = Object.assign({}, current);
      next[streamId] = true;
      return next;
    });
  }

  function completePreview(streamId: string, failure?: string) {
    if (activePreviewIdRef.current === streamId) activePreviewIdRef.current = '';
    if (failure === 'Preview cancelled') {
      // An interrupted preview is not a failure: clear it so the tile retries when shown again.
      releaseInterruptedPreview(streamId);
      pumpPreview();
      return;
    }
    if (failure && attemptedPreviewRef.current[streamId]) {
      previewFailuresRef.current[streamId] = failure;
      setPreviewFailures(Object.assign({}, previewFailuresRef.current));
    }
    markPreviewSettled(streamId);
    pumpPreview();
  }

  function savePreviewSnapshot(streamId: string, image: string) {
    previewSnapshotsRef.current[streamId] = image;
    delete previewFailuresRef.current[streamId];
    setPreviewSnapshots(Object.assign({}, previewSnapshotsRef.current));
    setPreviewFailures(Object.assign({}, previewFailuresRef.current));
    markPreviewSettled(streamId);
  }

  function cancelPreviewJobs() {
    var controls = Object.keys(previewControlsRef.current).map(function (streamId) { return previewControlsRef.current[streamId]; });
    controls.forEach(function (item) { item.stop().catch(function () {}); });
  }

  function resetPreviewCollection() {
    cancelPreviewJobs();
    previewControlsRef.current = {};
    attemptedPreviewRef.current = {};
    previewQueueRef.current = [];
    activePreviewIdRef.current = '';
    if (pumpTimerRef.current !== null) { window.clearTimeout(pumpTimerRef.current); pumpTimerRef.current = null; }
    previewSnapshotsRef.current = {};
    previewFailuresRef.current = {};
    setPreviewSnapshots({});
    setPreviewFailures({});
    setSettledPreviews({});
  }

  function apiGet<T>(params: { [key: string]: string }): Promise<T> {
    var requestParams = Object.assign({}, params);
    if (selectedSource && params.action !== 'status') requestParams.source_id = selectedSource;
    var query = new URLSearchParams(requestParams);
    return fetch(XTREAM_API_URL + '?' + query.toString(), { credentials: 'same-origin' }).then(function (response) {
      if (response.status === 401) {
        if (props.onUnauthorized) props.onUnauthorized();
        throw new Error(translate('Session expired'));
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error(payload && payload.error ? translate(payload.error) : translate('Xtream request failed'));
        return payload as T;
      });
    });
  }

  useEffect(
    function () {
      if (!props.isActive) return;
      var cancelled = false;
      setConfigured(null);
      setMessage('');
      apiGet<{ configured: boolean; sources?: XtreamSourceStatus[]; activeSource?: string }>({ action: 'status', source_id: selectedSource })
        .then(function (result) {
          if (cancelled) return;
          var availableSources = Array.isArray(result.sources) ? result.sources : [];
          setSources(availableSources);
          if (!selectedSource && result.activeSource) {
            setSelectedSource(result.activeSource);
            return;
          }
          setConfigured(result.configured);
          if (!result.configured) {
            setMessage(availableSources.length > 0 ? 'Choose an enabled Xtream source in Dashboard settings.' : 'Add your Xtream provider in Dashboard settings.');
            return;
          }
          setLoading(true);
          return apiGet<XtreamCategory[]>({ action: 'categories' })
            .then(function (resultCategories) {
              if (cancelled) return;
              setCategories(resultCategories);
            });
        })
        .catch(function (error) {
          if (!cancelled) setMessage(error instanceof Error ? error.message : 'Unable to connect to the Xtream provider.');
        })
        .then(function () {
          if (!cancelled) setLoading(false);
        });
      return function () { cancelled = true; };
    },
    [props.isActive, selectedSource]
  );

  useEffect(
    function () {
      if (!props.isActive || configured !== true) return;
      var cancelled = false;
      if (!categoryId) {
        setChannels([]);
        setChannelsCategoryId('');
        setSelectedStreamId('');
        setMessage(categories.length > 0 ? 'Choose a category to load its live channels.' : 'No live categories are available.');
        setLoading(false);
        return function () { cancelled = true; };
      }
      setLoading(true);
      setMessage('');
      setChannels([]);
      setChannelsCategoryId('');
      setSelectedStreamId('');
      var params: { [key: string]: string } = { action: 'channels' };
      if (categoryId !== 'all') params.category_id = categoryId;
      apiGet<XtreamChannel[]>(params)
        .then(function (result) {
          if (cancelled) return;
          setChannels(result);
          setChannelsCategoryId(categoryId);
          setSelectedStreamId(result.length > 0 ? result[0].streamId : '');
          if (result.length === 0) setMessage(translate('No live channels in this category.'));
        })
        .catch(function (error) {
          if (!cancelled) setMessage(error instanceof Error ? error.message : 'Unable to load channels.');
        })
        .then(function () {
          if (!cancelled) setLoading(false);
        });
      return function () { cancelled = true; };
    },
    [props.isActive, configured, categoryId, categories.length]
  );

  var selectedChannel = channels.find(function (channel) { return channel.streamId === selectedStreamId; }) || null;

  useEffect(
    function () {
      if (!props.isActive || configured !== true || !categoryId || channelsCategoryId !== categoryId || channels.length === 0) {
        setEpgLoading(false);
        setEpgProgress({ done: 0, total: 0 });
        return;
      }
      var cancelled = false;
      var cache = readXtreamEpgCache(selectedSource);
      setEpgCache(cache);
      var now = Date.now();
      var staleChannels = channels.filter(function (channel) {
        var entry = cache[channel.streamId];
        return !entry || now - entry.fetchedAt >= XTREAM_EPG_CACHE_TTL_MS;
      });
      if (staleChannels.length === 0) {
        setEpgLoading(false);
        setEpgProgress({ done: channels.length, total: channels.length });
        return function () { cancelled = true; };
      }

      setEpgLoading(true);
      setEpgProgress({ done: 0, total: staleChannels.length });
      var nextIndex = 0;
      var completed = 0;
      function fetchNext(): Promise<void> {
        if (cancelled || nextIndex >= staleChannels.length) return Promise.resolve();
        var channel = staleChannels[nextIndex];
        nextIndex += 1;
        return apiGet<XtreamProgram[]>({ action: 'epg', stream_id: channel.streamId, limit: '8' })
          .then(function (result) {
            var nextCache = Object.assign({}, cache);
            nextCache[channel.streamId] = {
              fetchedAt: Date.now(),
              programs: compactEpgPrograms(result),
            };
            cache = nextCache;
            writeStorageJSON(xtreamEpgCacheKey(selectedSource), trimXtreamEpgCache(cache));
            if (!cancelled) setEpgCache(cache);
          })
          .catch(function () {
            // Failed channels remain uncached so the next refresh can retry them.
          })
          .then(function () {
            completed += 1;
            if (!cancelled && (completed % 4 === 0 || completed === staleChannels.length)) {
              setEpgProgress({ done: completed, total: staleChannels.length });
            }
            return fetchNext();
          });
      }
      var workerCount = Math.min(3, staleChannels.length);
      var workers: Promise<void>[] = [];
      for (var worker = 0; worker < workerCount; worker += 1) workers.push(fetchNext());
      Promise.all(workers).then(function () {
        if (!cancelled) {
          setEpgCache(cache);
          setEpgLoading(false);
        }
      });
      return function () { cancelled = true; };
    },
    [props.isActive, configured, categoryId, channelsCategoryId, channels, epgRefreshToken, selectedSource]
  );

  useEffect(function () {
    if (!props.isActive || view !== 'detail' || !selectedStreamId) return;
    var cancelled = false;
    var completed = false;
    var streamID = selectedStreamId;
    var fullCacheKey = selectedSource + ':' + streamID;
    if (fullEpgFetchedRef.current[fullCacheKey]) {
      setFullGuideLoading(false);
      return;
    }
    fullEpgFetchedRef.current[fullCacheKey] = true;
    setFullGuideLoading(true);
    apiGet<XtreamProgram[]>({ action: 'epg', stream_id: streamID, full: '1' })
      .then(function (result) {
        if (cancelled) return;
        var nextCache = Object.assign({}, readXtreamEpgCache(selectedSource));
        nextCache[streamID] = { fetchedAt: Date.now(), programs: compactEpgPrograms(result) };
        nextCache = trimXtreamEpgCache(nextCache);
        writeStorageJSON(xtreamEpgCacheKey(selectedSource), nextCache);
        setEpgCache(nextCache);
        completed = true;
        setFullGuideLoading(false);
      })
      .catch(function () {
        if (!cancelled) {
          fullEpgFetchedRef.current[fullCacheKey] = false;
          setFullGuideLoading(false);
        }
      });
    return function () {
      cancelled = true;
      if (!completed) fullEpgFetchedRef.current[fullCacheKey] = false;
      setFullGuideLoading(false);
    };
  }, [props.isActive, view, selectedStreamId, selectedSource]);

  useEffect(function () {
    if (!props.isActive) return;
    var timer = window.setInterval(function () { setNowMs(Date.now()); }, 60 * 1000);
    return function () { window.clearInterval(timer); };
  }, [props.isActive]);

  useEffect(function () {
    if (props.isActive) setMuted(true);
    playbackRetryCountRef.current = 0;
  }, [props.isActive, selectedStreamId]);

  useEffect(function () {
    setPlaybackReady(false);
    if (!props.isActive || (view !== 'detail' && !gridPlayerOpen) || !selectedStreamId) return;
    setVideoStatus(translate('Waiting for preview streams to close…'));
    var timer = window.setTimeout(function () { setPlaybackReady(true); }, 900);
    return function () { window.clearTimeout(timer); };
  }, [props.isActive, view, gridPlayerOpen, selectedStreamId, playbackAttempt, playbackRequest]);

  useEffect(
    function () {
      var video = videoRef.current;
      if (!props.isActive || (view !== 'detail' && !gridPlayerOpen) || !playbackReady || !selectedChannel || !video) return;
      var activeVideo = video;
      var activeChannel = selectedChannel;
      var cancelled = false;
      var hls: Hls | null = null;
      var retryTimer: number | null = null;
      var mpegtsPlayer: { on: (event: string, listener: (...args: any[]) => void) => void; attachMediaElement: (mediaElement: HTMLMediaElement) => void; load: () => void; play: () => Promise<void> | void; pause: () => void; unload: () => void; detachMediaElement: () => void; destroy: () => void } | null = null;
      function reportPlaybackError(statusCode?: number, detail?: string) {
        if (cancelled || retryTimer !== null) return;
        var delay = Math.min(1500 * Math.pow(2, playbackRetryCountRef.current), 30000);
        playbackRetryCountRef.current += 1;
        var reason = statusCode ? 'HTTP ' + statusCode : detail ? translate(detail) : translate('stream error');
        setVideoStatus(reason + ' · ' + translate('retrying in') + ' ' + Math.ceil(delay / 1000) + 's…');
        retryTimer = window.setTimeout(function () {
          retryTimer = null;
          if (!cancelled) setPlaybackAttempt(function (current) { return current + 1; });
        }, delay);
      }
      function markLive() {
        if (cancelled) return;
        playbackRetryCountRef.current = 0;
        if (retryTimer !== null) { window.clearTimeout(retryTimer); retryTimer = null; }
        setVideoStatus(translate('Live'));
      }
      function markMediaError() {
        reportPlaybackError(undefined, 'The browser reported a media error');
      }
      activeVideo.addEventListener('playing', markLive);
      activeVideo.addEventListener('error', markMediaError);
      activeVideo.muted = muted;
      activeVideo.playsInline = true;
      activeVideo.controls = true;
      setVideoStatus(translate('Loading') + ' ' + activeChannel.name);

      if (activeChannel.streamFormat === 'ts') {
        import('mpegts.js').then(function (module) {
          if (cancelled) return;
          var MpegtsRuntime = module.default;
          if (!MpegtsRuntime.isSupported()) {
            setVideoStatus(translate('MPEG-TS playback is not supported in this browser.'));
            return;
          }
          mpegtsPlayer = MpegtsRuntime.createPlayer(
            { type: 'mpegts', isLive: true, url: activeChannel.streamUrl, cors: true },
            { enableWorker: false, enableStashBuffer: true, stashInitialSize: 384 * 1024, liveBufferLatencyChasing: true }
          );
          mpegtsPlayer.on(MpegtsRuntime.Events.ERROR, function (_type: string, detail: string, info?: { code?: number; msg?: string }) {
            if (cancelled) return;
            var statusCode = info && info.code && info.code > 0 ? info.code : undefined;
            var errorDetail = [detail, info && info.msg].filter(function (part) { return Boolean(part); }).join(': ');
            reportPlaybackError(statusCode, errorDetail || 'The browser could not continue the MPEG-TS request.');
          });
          mpegtsPlayer.attachMediaElement(activeVideo);
          mpegtsPlayer.load();
          var playResult = mpegtsPlayer.play();
          if (playResult && typeof (playResult as Promise<void>).catch === 'function') {
            (playResult as Promise<void>).catch(function () {
              if (!cancelled) setVideoStatus(translate('Tap play to start'));
            });
          }
        }).catch(function () {
          if (!cancelled) reportPlaybackError(undefined, translate('MPEG-TS player could not be loaded'));
        });
        return function () {
          cancelled = true;
          if (retryTimer !== null) window.clearTimeout(retryTimer);
          activeVideo.removeEventListener('playing', markLive);
          activeVideo.removeEventListener('error', markMediaError);
          if (mpegtsPlayer) {
            mpegtsPlayer.pause();
            mpegtsPlayer.unload();
            mpegtsPlayer.detachMediaElement();
            mpegtsPlayer.destroy();
          }
          activeVideo.pause();
          activeVideo.removeAttribute('src');
          activeVideo.load();
        };
      }

      import('hls.js').then(function (module) {
        if (cancelled) return;
        var HlsRuntime = module.default;
        if (HlsRuntime.isSupported()) {
          hls = new HlsRuntime({ lowLatencyMode: false, maxBufferLength: 20 });
          hls.loadSource(activeChannel.streamUrl);
          hls.attachMedia(activeVideo);
          hls.on(HlsRuntime.Events.MANIFEST_PARSED, function () {
            if (cancelled) return;
            setVideoStatus(translate('Live'));
            activeVideo.play().catch(function () { setVideoStatus(translate('Tap play to start')); });
          });
          hls.on(HlsRuntime.Events.ERROR, function (_event, data) {
            if (cancelled || !data.fatal) return;
            var statusCode = data.response && data.response.code;
            reportPlaybackError(statusCode);
          });
          return;
        }
        if (activeVideo.canPlayType('application/vnd.apple.mpegurl')) {
          activeVideo.src = activeChannel.streamUrl;
          activeVideo.load();
          activeVideo.play().then(function () {
            if (!cancelled) setVideoStatus(translate('Live'));
          }).catch(function () {
            if (!cancelled) setVideoStatus(translate('Tap play to start'));
          });
        } else {
          setVideoStatus(translate('HLS playback is not supported in this browser.'));
        }
      }).catch(function () {
        if (!cancelled) reportPlaybackError(undefined, translate('HLS player could not be loaded'));
      });

      return function () {
        cancelled = true;
        if (retryTimer !== null) window.clearTimeout(retryTimer);
        activeVideo.removeEventListener('playing', markLive);
        activeVideo.removeEventListener('error', markMediaError);
        if (hls) hls.destroy();
        if (mpegtsPlayer) {
          mpegtsPlayer.pause();
          mpegtsPlayer.unload();
          mpegtsPlayer.detachMediaElement();
          mpegtsPlayer.destroy();
          mpegtsPlayer = null;
        }
        activeVideo.pause();
        activeVideo.removeAttribute('src');
        activeVideo.load();
      };
    },
    [props.isActive, view, gridPlayerOpen, playbackReady, playbackAttempt, playbackRequest, selectedChannel ? selectedChannel.streamUrl : '', selectedChannel ? selectedChannel.streamFormat : '']
  );

  useEffect(function () {
    var video = videoRef.current;
    if (video) video.muted = muted;
  }, [muted]);

  var filteredChannels = channels.filter(function (channel) {
    return channelNameAllowsPreview(channel.name) && channel.name.toLowerCase().indexOf(search.trim().toLowerCase()) >= 0;
  });
  var selectedSourceStatus = sources.find(function (source) { return source.id === selectedSource; }) || null;
  var allowedCategoryIDs = selectedSourceStatus && selectedSourceStatus.categoriesConfigured ? selectedSourceStatus.categoryIds || [] : null;
  var visibleCategories = categories.filter(function (category) { return !allowedCategoryIDs || allowedCategoryIDs.indexOf(category.categoryId) >= 0; });
  var categoryPages = Math.max(1, Math.ceil(visibleCategories.length / tileCount));
  var channelPages = Math.max(1, Math.ceil(filteredChannels.length / tileCount));
  var visibleCategoryTiles = visibleCategories.slice(page * tileCount, (page + 1) * tileCount);
  var visibleChannelTiles = filteredChannels.slice(page * tileCount, (page + 1) * tileCount);
  var settledChannelCount = visibleChannelTiles.filter(function (channel) { return Boolean(settledPreviews[channel.streamId]); }).length;
  var gridPreparing = view === 'channels' && visibleChannelTiles.length > 0 && settledChannelCount < visibleChannelTiles.length;
  var manageCategories = categories.slice(page * tileCount, (page + 1) * tileCount);
  var programs = selectedStreamId && epgCache[selectedStreamId] ? epgCache[selectedStreamId].programs : [];
  var currentProgram = findCurrentProgram(programs, nowMs) || null;
  var nextPrograms = programs.filter(function (program) {
    return program !== currentProgram;
  });

  function handleCategoryChange(event: Event) {
    markInterruptedPreviewsForRetry();
    cancelPreviewJobs();
    activePreviewIdRef.current = '';
    setChannels([]);
    setChannelsCategoryId('');
    setCategoryId((event.currentTarget as HTMLSelectElement).value);
    setView('channels');
    setPage(0);
  }

  function handleSearch(event: Event) {
    setSearch((event.currentTarget as HTMLInputElement).value);
    setPage(0);
  }

  function updateTileCount(event: Event) {
    var count = Number((event.currentTarget as HTMLSelectElement).value);
    if ([4, 8, 12, 16, 20].indexOf(count) < 0) return;
    setTileCount(count);
    setPage(0);
    writeStorageJSON(XTREAM_TILE_COUNT_KEY, count);
  }

  function startSwipe(event: TouchEvent) {
    var touch = event.touches[0];
    if (touch) swipeStartRef.current = { x: touch.clientX, y: touch.clientY };
  }

  function finishSwipe(event: TouchEvent) {
    var start = swipeStartRef.current;
    swipeStartRef.current = null;
    var touch = event.changedTouches[0];
    if (!start || !touch) return;
    var dx = touch.clientX - start.x;
    var dy = touch.clientY - start.y;
    if (Math.abs(dx) < 55 || Math.abs(dx) < Math.abs(dy) * 1.25) return;
    var direction = dx < 0 ? 1 : -1;
    if (view === 'detail') {
      var index = filteredChannels.findIndex(function (channel) { return channel.streamId === selectedStreamId; });
      if (index >= 0 && filteredChannels.length > 1) {
        var next = (index + direction + filteredChannels.length) % filteredChannels.length;
        setPlaybackReady(false);
        setPlaybackAttempt(0);
        setPlaybackRequest(playbackRequest + 1);
        setSelectedStreamId(filteredChannels[next].streamId);
      }
      return;
    }
    var count = view === 'categories' ? categoryPages : view === 'manage' ? Math.max(1, Math.ceil(categories.length / tileCount)) : channelPages;
    if (view === 'channels') {
      // Cancel the running preview; finished stills stay, interrupted ones retry on arrival.
      markInterruptedPreviewsForRetry();
      cancelPreviewJobs();
      activePreviewIdRef.current = '';
      previewQueueRef.current = [];
    }
    setPage(function (current) { return (current + direction + count) % count; });
  }

  function openChannelMatrix() {
    var index = filteredChannels.findIndex(function (channel) { return channel.streamId === selectedStreamId; });
    // Leaving detail tears down the player; keep finished stills, retry interrupted ones.
    markInterruptedPreviewsForRetry();
    cancelPreviewJobs();
    activePreviewIdRef.current = '';
    setPlaybackReady(false);
    setView('channels');
    setPage(index >= 0 ? Math.floor(index / tileCount) : 0);
  }

  function openChannel(channel: XtreamChannel) {
    if (openingChannelRef.current) return;
    openingChannelRef.current = true;
    var stopFunctions = Object.keys(previewControlsRef.current).map(function (streamId) {
      return previewControlsRef.current[streamId].stop;
    });
    var stopPromises = stopFunctions.map(function (stop) {
      try { return stop().catch(function () {}); }
      catch (_error) { return Promise.resolve(); }
    });
    // Stop every grid preview before starting the selected full-view player.
    // The preview registry rejects any tile effects that race this transition.
    // Drop pending preloads and stop the running one; the player owns the streams now.
    previewQueueRef.current = [];
    if (pumpTimerRef.current !== null) { window.clearTimeout(pumpTimerRef.current); pumpTimerRef.current = null; }
    markInterruptedPreviewsForRetry();
    activePreviewIdRef.current = '';
    setPlaybackReady(false);
    setPlaybackAttempt(0);
    setPlaybackRequest(function (current) { return current + 1; });
    setVideoStatus(translate('Loading…'));
    setSelectedStreamId(channel.streamId);
    setGridPlayerOpen(true);
    Promise.all(stopPromises).then(function () {
      openingChannelRef.current = false;
    });
  }

  function openCategory(category: XtreamCategory) {
    categoriesPageRef.current = page;
    markInterruptedPreviewsForRetry();
    cancelPreviewJobs();
    activePreviewIdRef.current = '';
    setCategoryId(category.categoryId);
    setView('channels');
    setPage(0);
    setSearch('');
  }

  function openCategoryManager() {
    var saved = selectedSourceStatus;
    setDraftCategoryIDs(saved && saved.categoriesConfigured ? (saved.categoryIds || []).slice() : categories.map(function (category) { return category.categoryId; }));
    categoriesPageRef.current = page;
    setView('manage');
    setPage(0);
  }

  function toggleDraftCategory(id: string) {
    setDraftCategoryIDs(function (current) {
      return current.indexOf(id) >= 0 ? current.filter(function (item) { return item !== id; }) : current.concat([id]);
    });
  }

  function selectAllCategories(selectAll: boolean) {
    setDraftCategoryIDs(selectAll ? categories.map(function (category) { return category.categoryId; }) : []);
  }

  function saveCategorySelection() {
    if (!selectedSource || savingCategories) return;
    var allIDs = categories.map(function (category) { return category.categoryId; });
    var normalized = draftCategoryIDs.filter(function (id) { return allIDs.indexOf(id) >= 0; });
    var allSelected = normalized.length === allIDs.length;
    setSavingCategories(true);
    fetch(XTREAM_API_URL + '?action=save_categories', {
      method: 'POST', credentials: 'same-origin', cache: 'no-store',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ sourceId: selectedSource, categoriesConfigured: !allSelected, categoryIds: allSelected ? [] : normalized }),
    }).then(function (response) {
      if (response.status === 401) {
        if (props.onUnauthorized) props.onUnauthorized();
        throw new Error(translate('Session expired'));
      }
      if (!response.ok) return response.json().then(function (payload) { throw new Error(payload && payload.error ? translate(payload.error) : translate('Unable to save category selection')); });
      setSources(function (current) { return current.map(function (source) {
        return source.id === selectedSource ? Object.assign({}, source, { categoriesConfigured: !allSelected, categoryIds: allSelected ? [] : normalized }) : source;
      }); });
      cancelPreviewJobs();
      setCategoryId('');
      setChannels([]);
      setSelectedStreamId('');
      setView('categories');
      setPage(0);
      setMessage('');
    }).catch(function (error) {
      setMessage(error instanceof Error ? error.message : 'Unable to save category selection.');
    }).then(function () { setSavingCategories(false); });
  }

  function refreshCategoryEpg() {
    if (!categoryId || channels.length === 0 || epgLoading) return;
    var cache = readXtreamEpgCache(selectedSource);
    channels.forEach(function (channel) { delete cache[channel.streamId]; });
    writeStorageJSON(xtreamEpgCacheKey(selectedSource), cache);
    setEpgCache(cache);
    setEpgRefreshToken(epgRefreshToken + 1);
  }

  function toggleMuted() {
    var video = videoRef.current;
    var nextMuted = !muted;
    if (video) video.muted = nextMuted;
    setMuted(nextMuted);
  }

  return (
    <main class="xtream-page">
      <header class="xtream-header">
        <div>
          <div class="xtream-eyebrow">GLANCE · XTREAM</div>
          <h1>{view === 'categories' || view === 'manage' ? translate('Live TV categories') : view === 'channels' ? (categories.find(function (item) { return item.categoryId === categoryId; })?.categoryName || translate('Channels')) : (selectedChannel ? selectedChannel.name : translate('Live TV & EPG'))}</h1>
          <p>{view === 'categories' ? String(visibleCategories.length) + ' ' + translate('categories') : view === 'manage' ? translate('Choose which categories appear') : view === 'channels' ? String(filteredChannels.length) + ' ' + translate('channels') + ' · ' + translate('swipe to browse') : translate('Live playback and full programme guide')}</p>
        </div>
        {configured ? (
          <div class="xtream-header-controls">
            {sources.filter(function (source) { return source.enabled && source.configured; }).length > 1 ? (
              <label class="xtream-category-control">
                <span>{translate('Provider')}</span>
                <select value={selectedSource} onChange={function (event) {
                  resetPreviewCollection();
                  setSelectedSource((event.currentTarget as HTMLSelectElement).value);
                  setConfigured(null); setCategories([]); setCategoryId(''); setChannels([]); setSelectedStreamId(''); setPlaybackAttempt(0); setView('categories'); setPage(0); setMessage('');
                }} aria-label={translate('Xtream provider')}>
                  {sources.filter(function (source) { return source.enabled && source.configured; }).map(function (source) {
                    return <option value={source.id}>{source.name}</option>;
                  })}
                </select>
              </label>
            ) : null}
            <label class="xtream-category-control xtream-tile-count">
              <span>{translate('Tiles')}</span>
              <select value={tileCount} onChange={updateTileCount} aria-label={translate('Number of tiles to display')}>
                {[4, 8, 12, 16, 20].map(function (count) { return <option value={count}>{count}</option>; })}
              </select>
            </label>
            {view === 'categories' && selectedSourceStatus ? <button type="button" class="xtream-action" onClick={openCategoryManager}>{translate('Choose categories')}</button> : null}
            {view === 'channels' || view === 'detail' ? <input class="xtream-search" type="search" value={search} onInput={handleSearch} placeholder={translate('Search channels')} aria-label={translate('Search live channels')} /> : null}
          </div>
        ) : null}
      </header>

      {configured === null ? (
        <div class="xtream-notice" role="status">{translate('Checking Xtream configuration…')}</div>
      ) : configured === false ? (
        <div class="xtream-notice" role="status">
          <h2>{translate('Configure your Xtream account')}</h2>
          <p>{message}</p>
          <p>{translate('Credentials are stored encrypted. Direct stream URLs, which may contain provider credentials, are sent to your browser for playback.')}</p>
        </div>
      ) : view === 'channels' && message && channels.length === 0 && !loading ? (
        <div class="xtream-notice" role="alert"><button type="button" class="xtream-action" onClick={function () { setView('categories'); setPage(categoriesPageRef.current); }}>{translate('Categories')}</button>{message}</div>
      ) : view === 'categories' ? (
        <section class="xtream-stage" onTouchStart={startSwipe} onTouchEnd={finishSwipe} aria-label="Xtream categories">
          <div class="xtream-stage-toolbar"><span>{translate('Choose a category · swipe to browse')}</span><strong>{translate('Group')} {page + 1} / {categoryPages}</strong>{selectedSourceStatus ? <span>{visibleCategories.length} {translate('available')}</span> : null}</div>
          <div class="xtream-tile-grid">
            {visibleCategoryTiles.map(function (category) {
              return <button type="button" class="xtream-category-tile" onClick={function () { openCategory(category); }}>{category.categoryName}</button>;
            })}
            {visibleCategories.length === 0 ? <div class="xtream-empty">{message || (allowedCategoryIDs ? translate('No categories are selected. Choose categories to change this.') : translate('No live categories are available.'))}</div> : null}
          </div>
        </section>
      ) : view === 'manage' ? (
        <section class="xtream-stage" onTouchStart={startSwipe} onTouchEnd={finishSwipe} aria-label="Choose visible categories">
          <div class="xtream-stage-toolbar"><button type="button" class="xtream-action" onClick={function () { setView('categories'); setPage(categoriesPageRef.current); }}>{translate('Back')}</button><span>{translate('Select the Xtream categories you want to show')}</span><strong>{translate('Group')} {page + 1} / {Math.max(1, Math.ceil(categories.length / tileCount))}</strong>{message ? <span role="alert">{message}</span> : null}</div>
          <div class="xtream-category-manager">
            {manageCategories.map(function (category) {
              var checked = draftCategoryIDs.indexOf(category.categoryId) >= 0;
              return <label class="xtream-category-option"><input type="checkbox" checked={checked} onChange={function () { toggleDraftCategory(category.categoryId); }} /><span>{category.categoryName}</span></label>;
            })}
          </div>
          <div class="xtream-manager-footer">
            <button type="button" class="xtream-action" onClick={function () { selectAllCategories(true); }}>{translate('Select all')}</button>
            <button type="button" class="xtream-action" onClick={function () { selectAllCategories(false); }}>{translate('Select none')}</button>
            <button type="button" class="xtream-action" onClick={saveCategorySelection} disabled={savingCategories}>{savingCategories ? translate('Saving…') : translate('Save categories')}</button>

          </div>
        </section>
      ) : view === 'channels' ? (
        <section class="xtream-stage" onTouchStart={startSwipe} onTouchEnd={finishSwipe} aria-label="Channels in category">
          <div class="xtream-stage-toolbar"><button type="button" class="xtream-action" onClick={function () { cancelPreviewJobs(); setView('categories'); setPage(categoriesPageRef.current); }}>{translate('Categories')}</button><span>{loading ? translate('Loading channels…') : gridPreparing ? translate('Preparing channels') + ' ' + settledChannelCount + ' / ' + visibleChannelTiles.length + '…' : String(filteredChannels.length) + ' ' + translate('channels') + ' · ' + translate('swipe to browse')}</span><strong>{translate('Group')} {page + 1} / {channelPages}</strong></div>
          <div class="xtream-tile-grid xtream-channel-grid">
            {visibleChannelTiles.map(function (channel) {
              var currentTitle = findCurrentProgram(epgCache[channel.streamId]?.programs || [], nowMs)?.title;
              return <XtreamChannelPreview key={channel.streamId + '-' + previewGridEpoch} channel={channel} programTitle={currentTitle || (epgCache[channel.streamId] ? translate('No current programme data') : undefined)} snapshot={previewSnapshots[channel.streamId]} alreadyAttempted={Boolean(attemptedPreviewRef.current[channel.streamId])} failureMessage={previewFailures[channel.streamId]} registerPreview={registerPreview} onSnapshot={savePreviewSnapshot} onPreviewComplete={completePreview} onSelect={function () { openChannel(channel); }} />;
            })}
            {loading && channels.length === 0 ? <div class="xtream-empty">{translate('Loading channels…')}</div> : null}
            {!loading && filteredChannels.length === 0 ? <div class="xtream-empty">{translate('No matching channels.')}</div> : null}
          </div>
        </section>
      ) : (
        <div class="xtream-layout" onTouchStart={startSwipe} onTouchEnd={finishSwipe}>
          <section class="xtream-channel-panel" aria-label={translate('Live channels')}>
            <div class="xtream-channel-list-header">
              <button type="button" class="xtream-action" onClick={openChannelMatrix}>{translate('Channel matrix')}</button>
              <span>{filteredChannels.length}{epgLoading ? ' · EPG ' + epgProgress.done + '/' + epgProgress.total : ''}</span>
            </div>
            <div class="xtream-channel-list">
              {filteredChannels.map(function (channel) {
                var active = channel.streamId === selectedStreamId;
                return (
                  <button
                    type="button"
                    class={active ? 'xtream-channel xtream-channel-active' : 'xtream-channel'}
                    onClick={function () { setPlaybackReady(false); setPlaybackAttempt(0); setPlaybackRequest(playbackRequest + 1); setSelectedStreamId(channel.streamId); setView('detail'); }}
                    aria-current={active ? 'true' : undefined}
                  >
                    {channel.icon ? <img src={channel.icon} alt="" loading="eager" /> : <span class="xtream-channel-placeholder">TV</span>}
                    <span class="xtream-channel-copy">
                      <span class="xtream-channel-name">{channel.name}</span>
                      <span class="xtream-channel-program">
                        {findCurrentProgram(epgCache[channel.streamId]?.programs || [], nowMs)?.title || (epgCache[channel.streamId] ? translate('No current programme data') : epgLoading ? translate('Loading programme guide…') : translate('Programme guide not loaded'))}
                      </span>
                    </span>
                    {channel.number ? <span class="xtream-channel-number">{channel.number}</span> : null}
                  </button>
                );
              })}
              {loading && channels.length === 0 ? <div class="xtream-empty">Loading channels…</div> : null}
              {!loading && filteredChannels.length === 0 ? <div class="xtream-empty">No matching channels.</div> : null}
            </div>
          </section>

          <section class="xtream-main-panel" aria-label={translate('Live player and programme guide')}>
            <div class="xtream-player-card">
              {selectedChannel ? (
                <>
                  <div class="xtream-player-heading">
                    <h2>{selectedChannel.name}</h2>
                    <span class="xtream-live-badge">{translate('LIVE')}</span>
                  </div>
                  <div class="xtream-video-wrap">
                    <video ref={videoRef} class="xtream-video" muted={muted} playsInline controls preload="none" />
                    {!selectedChannel ? <div class="xtream-video-placeholder">{translate('Select a channel')}</div> : null}
                  </div>
                  <div class="xtream-player-footer">
                    <span>{videoStatus}</span>
                    <button type="button" class="xtream-action" onClick={toggleMuted}>{muted ? translate('Enable sound') : translate('Mute')}</button>
                  </div>
                </>
              ) : <div class="xtream-empty">{translate('Select a channel to watch live.')}</div>}
            </div>

            <section class="xtream-epg-card" aria-label={translate('Electronic programme guide')}>
              <div class="xtream-epg-heading">
                <div>
                  <div class="xtream-eyebrow">{translate('PROGRAMME GUIDE')}</div>
                  <h2>{selectedChannel ? selectedChannel.name : translate('EPG')}</h2>
                </div>
                <div class="xtream-epg-tools">
                  <span>{fullGuideLoading ? translate('Loading full EPG…') : epgLoading ? translate('Loading') + ' ' + epgProgress.done + '/' + epgProgress.total : translate('Full EPG')}</span>
                  {categoryId && channels.length > 0 ? (
                    <button type="button" class="xtream-epg-refresh" onClick={refreshCategoryEpg} disabled={epgLoading} aria-label={translate('Refresh EPG for this category')} title={translate('Refresh EPG for this category')}>
                      {epgLoading ? '…' : '↻'}
                    </button>
                  ) : null}
                </div>
              </div>
              {currentProgram ? (
                <article class="xtream-program xtream-program-current">
                  <div class="xtream-program-time">{formatProgramTime(programTimestamp(currentProgram, true))}–{formatProgramTime(programTimestamp(currentProgram, false))} · {translate('NOW')}</div>
                  <h3>{currentProgram.title || translate('Current programme')}</h3>
                  {currentProgram.description ? <p>{currentProgram.description}</p> : null}
                </article>
              ) : null}
              {nextPrograms.map(function (program) {
                return (
                  <article class="xtream-program">
                    <div class="xtream-program-time">{formatProgramTime(programTimestamp(program, true))}–{formatProgramTime(programTimestamp(program, false))}</div>
                    <h3>{program.title || translate('Programme')}</h3>
                    {program.description ? <p>{program.description}</p> : null}
                  </article>
                );
              })}
              {!epgLoading && !currentProgram && nextPrograms.length === 0 ? <div class="xtream-empty">{translate('No programme data for this channel.')}</div> : null}
            </section>
          </section>
        </div>
      )}
      {gridPlayerOpen && selectedChannel ? (
        <div class="xtream-grid-player-overlay" role="dialog" aria-modal="true" aria-label={translate('Playing') + ' ' + selectedChannel.name}>
          <div class="xtream-grid-player-heading">
            <strong>{selectedChannel.name}</strong>
            <button type="button" class="xtream-action" onClick={function () { markInterruptedPreviewsForRetry(); cancelPreviewJobs(); activePreviewIdRef.current = ''; setPlaybackReady(false); setGridPlayerOpen(false); setPreviewGridEpoch(function (current) { return current + 1; }); }}>{translate('Close player')}</button>
          </div>
          <video ref={videoRef} class="xtream-grid-player-video" muted={muted} playsInline controls preload="none" />
          <div class="xtream-grid-player-footer">
            <span>{videoStatus}</span>
            <button type="button" class="xtream-action" onClick={toggleMuted}>{muted ? translate('Enable sound') : translate('Mute')}</button>
          </div>
        </div>
      ) : null}
    </main>
  );
}
