import { useEffect, useRef, useState } from 'preact/hooks';
import type Hls from 'hls.js';
import type { MediaPlayerClass } from 'dashjs';

var STREAMS_API_URL = '/api/streams';
var DEFAULT_STREAMS_PER_PAGE = 4;
var STREAMS_PAGE_STEP = 4;
var MAX_STREAMS_PER_PAGE = 20;
var STREAM_ROTATE_MS = 60 * 1000;

function defaultStreamQuality() {
  return '360p';
}

interface LiveStream {
  name: string;
  url: string;
  logo?: string;
  format?: 'hls' | 'dash' | 'drm';
  externalUrl?: string;
  clearKeys?: { [keyId: string]: string };
  qualities?: { [quality: string]: string };
}

interface StreamSourceStatus { id: string; name: string; enabled: boolean; configured: boolean; }

interface StreamsResponse {
  fetchedAt: string;
  sources?: StreamSourceStatus[];
  activeSource?: string;
  streams: LiveStream[];
}

interface LiveStreamsDashboardProps {
  isActive: boolean;
  onUnauthorized?: () => void;
}

interface LiveStreamTileProps {
  stream: LiveStream;
  isActive: boolean;
  audible: boolean;
  pageSize: number;
  quality: string;
  onToggleSound: (url: string, audible: boolean) => void;
  onRefresh: () => void;
}

function LiveStreamTile(props: LiveStreamTileProps) {
  var videoRef = useRef<HTMLVideoElement>(null);
  var _statusState = useState('Connecting');
  var status = _statusState[0];
  var setStatus = _statusState[1];
  var _retryState = useState(0);
  var retryKey = _retryState[0];
  var setRetryKey = _retryState[1];
  var _pausedState = useState(false);
  var isPaused = _pausedState[0];
  var setIsPaused = _pausedState[1];
  var _fullscreenControlsState = useState(false);
  var fullscreenControls = _fullscreenControlsState[0];
  var setFullscreenControls = _fullscreenControlsState[1];

  useEffect(
    function () {
      var video = videoRef.current;
      if (!video || !props.isActive) return;
      if (props.stream.format === 'drm' && (!props.stream.clearKeys || Object.keys(props.stream.clearKeys).length === 0)) {
        setStatus('DRM keys unavailable');
        return;
      }
      var mediaElement = video;
      var hls: Hls | null = null;
      var dashPlayer: MediaPlayerClass | null = null;
      var alive = true;
      var nativePlayback = false;
      var hlsStarted = false;
      var dashStarted = false;
      mediaElement.muted = !props.audible;
      mediaElement.defaultMuted = !props.audible;
      mediaElement.autoplay = true;
      mediaElement.playsInline = true;
      mediaElement.preload = 'auto';
      setStatus('Connecting');

      function markPlaying() {
        if (!alive) return;
        setIsPaused(false);
        setStatus(
          mediaElement.videoWidth > 0
            ? 'LIVE ' + String(mediaElement.videoWidth) + '×' + String(mediaElement.videoHeight)
            : 'Playing · waiting for picture'
        );
      }
      function markVideoFrame() {
        if (alive && mediaElement.videoWidth > 0) {
          setStatus('LIVE ' + String(mediaElement.videoWidth) + '×' + String(mediaElement.videoHeight));
        }
      }
      function markPaused() {
        if (!alive || mediaElement.videoWidth <= 0) return;
        setIsPaused(true);
        setStatus('Paused');
      }
      function syncFullscreenControls() {
        var isFullscreen = document.fullscreenElement === mediaElement;
        setFullscreenControls(isFullscreen);
        if (!isFullscreen) mediaElement.controls = false;
      }
      function markFailed(detail?: string) {
        if (!alive) return;
        if (nativePlayback && !hlsStarted) {
          nativePlayback = false;
          startHlsPlayback();
        } else {
          setStatus(detail ? 'Unavailable: ' + detail : 'Unavailable');
        }
      }
      function markMediaFailed() {
        var mediaError = mediaElement.error;
        markFailed(mediaError ? 'media error ' + String(mediaError.code) : 'media error');
      }
      function startDashPlayback() {
        if (!alive || dashStarted) return;
        dashStarted = true;
        setStatus('Loading DASH');
        import('dashjs')
          .then(function (dashModule) {
            if (!alive) return;
            if (!dashModule.supportsMediaSource()) {
              setStatus('DASH unsupported');
              return;
            }
            dashPlayer = dashModule.MediaPlayer().create();
            if (props.stream.clearKeys && Object.keys(props.stream.clearKeys).length > 0) {
              dashPlayer.setProtectionData({
                'org.w3.clearkey': { clearkeys: props.stream.clearKeys },
              });
            }
            var dashQualityBitrate = props.quality === '240p'
              ? 400
              : props.quality === '360p'
                ? 700
                : props.quality === '480p'
                  ? 1400
                  : props.quality === '720p' ? 3000 : 0;
            if (dashQualityBitrate > 0) {
              dashPlayer.updateSettings({ streaming: { abr: { maxBitrate: { video: dashQualityBitrate } } } });
            }
            dashPlayer.on('error', function (event: any) {
              if (!alive) return;
              var detail = event && event.error && event.error.message
                ? event.error.message
                : event && event.message ? event.message : 'DASH playback error';
              markFailed(detail);
            });
            dashPlayer.initialize(mediaElement, props.stream.url, true);
          })
          .catch(function () {
            if (alive) setStatus('DASH unavailable');
          });
      }

      function startHlsPlayback() {
        if (!alive || hlsStarted) return;
        hlsStarted = true;
        setStatus('Connecting');
        import('hls.js')
          .then(function (hlsModule) {
            if (!alive) return;
            var HlsRuntime = hlsModule.default;
            if (!HlsRuntime.isSupported()) {
              setStatus('HLS unsupported');
              return;
            }
            mediaElement.pause();
            mediaElement.removeAttribute('src');
            mediaElement.load();
            hls = new HlsRuntime({
              lowLatencyMode: false,
              maxBufferLength: 15,
              maxMaxBufferLength: 30,
            });
            hls.loadSource(props.stream.url);
            hls.attachMedia(mediaElement);
            hls.on(HlsRuntime.Events.MANIFEST_LOADING, function () {
              if (alive) setStatus('Loading manifest');
            });
            hls.on(HlsRuntime.Events.MANIFEST_PARSED, function () {
              if (alive) setStatus('Starting video');
              if (props.quality !== 'auto' && hls && hls.levels.length > 1) {
                var targetHeight = parseInt(props.quality, 10);
                var selectedLevel = -1;
                for (var levelIndex = 0; levelIndex < hls.levels.length; levelIndex++) {
                  var levelHeight = hls.levels[levelIndex].height || 0;
                  if (levelHeight > 0 && levelHeight <= targetHeight && (selectedLevel < 0 || levelHeight > hls.levels[selectedLevel].height)) {
                    selectedLevel = levelIndex;
                  }
                }
                if (selectedLevel < 0) selectedLevel = 0;
                hls.autoLevelCapping = selectedLevel;
                hls.currentLevel = selectedLevel;
              }
              mediaElement.play().catch(function (playError) {
                if (alive) setStatus('Tap to play' + (playError && playError.name ? ': ' + playError.name : ''));
              });
            });
            hls.on(HlsRuntime.Events.FRAG_LOADED, function () {
              if (alive) setStatus('Video data received');
            });
            hls.on(HlsRuntime.Events.ERROR, function (_event, data) {
              if (data.fatal) {
                var detail = String(data.details || data.type || 'HLS playback error');
                var responseCode = Number(data.response && data.response.code);
                if (responseCode > 0) detail += ' · HTTP ' + String(responseCode);
                else if (data.type === 'networkError') detail += ' · network/CORS';
                markFailed(detail);
              } else if (alive && data.details) setStatus('Buffering: ' + data.details);
            });
          })
          .catch(function () {
            if (alive) setStatus('HLS unavailable');
          });
      }

      mediaElement.addEventListener('playing', markPlaying);
      mediaElement.addEventListener('pause', markPaused);
      document.addEventListener('fullscreenchange', syncFullscreenControls);
      mediaElement.addEventListener('loadeddata', markVideoFrame);
      mediaElement.addEventListener('resize', markVideoFrame);
      mediaElement.addEventListener('error', markMediaFailed);
      if (props.stream.format === 'dash' || props.stream.format === 'drm') {
        startDashPlayback();
      } else if (mediaElement.canPlayType('application/vnd.apple.mpegurl')) {
        nativePlayback = true;
        mediaElement.src = props.stream.url;
        mediaElement.load();
        mediaElement.play().catch(function (playError) {
          if (alive) setStatus('Tap to play' + (playError && playError.name ? ': ' + playError.name : ''));
        });
      } else {
        startHlsPlayback();
      }

      return function () {
        alive = false;
        mediaElement.removeEventListener('playing', markPlaying);
        mediaElement.removeEventListener('pause', markPaused);
        document.removeEventListener('fullscreenchange', syncFullscreenControls);
        mediaElement.removeEventListener('loadeddata', markVideoFrame);
        mediaElement.removeEventListener('resize', markVideoFrame);
        mediaElement.removeEventListener('error', markMediaFailed);
        if (hls) hls.destroy();
        if (dashPlayer) dashPlayer.destroy();
        mediaElement.pause();
        mediaElement.removeAttribute('src');
        mediaElement.load();
      };
    },
    [props.stream.url, props.isActive, props.quality, retryKey]
  );

  useEffect(
    function () {
      var video = videoRef.current;
      if (video) video.muted = !props.audible;
    },
    [props.audible]
  );

  function toggleSound(event: Event) {
    event.stopPropagation();
    var nextAudible = !props.audible;
    var video = videoRef.current;
    // Change the property directly inside the tap gesture so mobile browsers
    // allow a user-requested unmute after muted autoplay.
    if (video) video.muted = !nextAudible;
    props.onToggleSound(props.stream.url, nextAudible);
  }

  function playFromTap() {
    if (props.stream.format === 'drm' && (!props.stream.clearKeys || Object.keys(props.stream.clearKeys).length === 0)) return;
    var video = videoRef.current;
    if (!video) return;
    var fullscreenVideo = video;
    if (fullscreenVideo.paused) {
      fullscreenVideo.play().catch(function () {
        setStatus('Stream unavailable');
      });
    }

    // Use the standard Fullscreen API and show native controls in fullscreen.
    if (typeof fullscreenVideo.requestFullscreen !== 'function') return;
    setFullscreenControls(true);
    fullscreenVideo.controls = true;
    try {
      var fullscreenRequest = fullscreenVideo.requestFullscreen();
      if (fullscreenRequest && typeof fullscreenRequest.catch === 'function') {
        fullscreenRequest.catch(function () {
          setFullscreenControls(false);
          fullscreenVideo.controls = false;
        });
      }
    } catch (_error) {
      setFullscreenControls(false);
      fullscreenVideo.controls = false;
    }
  }

  function togglePlayback(event: Event) {
    event.stopPropagation();
    var video = videoRef.current;
    if (!video) return;
    if (video.paused) {
      video.play().catch(function () {
        setStatus('Tap to resume');
      });
    } else {
      video.pause();
      setIsPaused(true);
      setStatus('Paused');
    }
  }

  return (
    <article class={'live-stream-tile live-stream-tile-' + String(props.pageSize)}>
      <div class="live-stream-video-wrap" onClick={playFromTap}>
        <video
          ref={videoRef}
          class="live-stream-video"
          autoPlay
          muted={!props.audible}
          playsInline
          controls={fullscreenControls || (!(props.stream.format === 'drm' && !props.stream.clearKeys) && status.indexOf('LIVE') !== 0 && status !== 'Paused')}
          crossOrigin="anonymous"
          preload="auto"
          aria-label={props.stream.name}
        />
        {(
          <div class={status.indexOf('LIVE') === 0 ? 'live-stream-status-overlay live-stream-status-live' : props.stream.format === 'drm' ? 'live-stream-status-overlay live-stream-status-drm' : 'live-stream-status-overlay'}>
            <span class={status.indexOf('Unavailable') === 0 ? 'live-stream-status-error' : ''}>
              {status}
            </span>
            {status.indexOf('Unavailable') === 0 || status === 'HLS unavailable' || status === 'HLS unsupported' || status === 'DASH unavailable' || status === 'DASH unsupported' ? (
              <button
                type="button"
                class="live-stream-retry"
                onClick={function (event) {
                  event.stopPropagation();
                  setRetryKey(retryKey + 1);
                  props.onRefresh();
                }}
              >
                Retry
              </button>
            ) : null}
            {props.stream.format === 'drm' && props.stream.externalUrl && status.indexOf('LIVE') !== 0 && status !== 'Paused' ? (
              <a
                class="live-stream-open-direct"
                href={props.stream.externalUrl}
                target="_blank"
                rel="noopener noreferrer"
                onClick={function (event) { event.stopPropagation(); }}
              >
                Open in RTP Play
              </a>
            ) : status.indexOf('Unavailable') === 0 || status === 'HLS unsupported' || status === 'HLS unavailable' || status === 'DASH unsupported' || status === 'DASH unavailable' ? (
              <a
                class="live-stream-open-direct"
                href={props.stream.url}
                target="_blank"
                rel="noopener noreferrer"
                onClick={function (event) { event.stopPropagation(); }}
              >
                Open stream directly
              </a>
            ) : null}
          </div>
        )}
        <div class="live-stream-name-overlay">
          {props.stream.logo ? (
            <img class="live-stream-logo" src={props.stream.logo} alt="" loading="lazy" />
          ) : null}
          <span>{props.stream.name}</span>
        </div>
        {props.stream.format !== 'drm' || Boolean(props.stream.clearKeys) ? <button
          type="button"
          class={isPaused ? 'live-stream-playback live-stream-playback-paused' : 'live-stream-playback'}
          onClick={togglePlayback}
          aria-label={isPaused ? 'Resume stream' : 'Pause stream'}
          title={isPaused ? 'Resume stream' : 'Pause stream'}
        >
          {isPaused ? (
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M8 5v14l11-7z" /></svg>
          ) : (
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 5h4v14H7zM15 5h4v14h-4z" /></svg>
          )}
        </button> : null}
        {props.stream.format !== 'drm' || Boolean(props.stream.clearKeys) ? <button
          type="button"
          class={props.audible ? 'live-stream-sound live-stream-sound-on' : 'live-stream-sound'}
          onClick={toggleSound}
          aria-label={props.audible ? 'Mute this stream' : 'Unmute this stream'}
          aria-pressed={props.audible}
          title={props.audible ? 'Mute this stream' : 'Unmute this stream'}
        >
          {props.audible ? (
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M4 10v4h4l5 4V6l-5 4H4z" />
              <path d="M16 9a5 5 0 0 1 0 6M18.5 6.5a9 9 0 0 1 0 11" />
            </svg>
          ) : (
            <svg viewBox="0 0 24 24" aria-hidden="true">
              <path d="M4 10v4h4l5 4V6l-5 4H4z" />
              <path d="m17 9 5 6m0-6-5 6" />
            </svg>
          )}
        </button> : null}
      </div>
    </article>
  );
}

export function LiveStreamsDashboard(props: LiveStreamsDashboardProps) {
  var _streamsState = useState<LiveStream[]>([]);
  var streams = _streamsState[0];
  var setStreams = _streamsState[1];
  var _sourceListState = useState<StreamSourceStatus[]>([]);
  var sources = _sourceListState[0];
  var setSources = _sourceListState[1];
  var _sourceState = useState('');
  var selectedSource = _sourceState[0];
  var setSelectedSource = _sourceState[1];
  var _loadingState = useState(false);
  var loading = _loadingState[0];
  var setLoading = _loadingState[1];
  var _errorState = useState<string | null>(null);
  var error = _errorState[0];
  var setError = _errorState[1];
  var _startState = useState(0);
  var startIndex = _startState[0];
  var setStartIndex = _startState[1];
  var _qualityState = useState(defaultStreamQuality());
  var quality = _qualityState[0];
  var setQuality = _qualityState[1];
  var _pageSizeState = useState(DEFAULT_STREAMS_PER_PAGE);
  var pageSize = _pageSizeState[0];
  var setPageSize = _pageSizeState[1];
  var _rotateState = useState(true);
  var rotate = _rotateState[0];
  var setRotate = _rotateState[1];
  var _audibleState = useState<string | null>(null);
  var audibleURL = _audibleState[0];
  var setAudibleURL = _audibleState[1];
  var _retryState = useState(0);
  var retryKey = _retryState[0];
  var setRetryKey = _retryState[1];
  var swipeStartRef = useRef<{ x: number; y: number } | null>(null);
  var suppressSwipeClickRef = useRef(false);
  var gridRef = useRef<HTMLElement>(null);
  var _gridLayoutState = useState({ columns: 2, rows: 2 });
  var gridLayout = _gridLayoutState[0];
  var setGridLayout = _gridLayoutState[1];

  useEffect(
    function () {
      if (!props.isActive) return;
      var cancelled = false;
      setLoading(true);
      setError(null);
      var requestParams = new URLSearchParams();
      if (selectedSource) requestParams.set('source_id', selectedSource);
      if (retryKey > 0) requestParams.set('refresh', '1');
      var requestQuery = requestParams.toString();
      var requestUrl = STREAMS_API_URL + (requestQuery ? '?' + requestQuery : '');
      fetch(requestUrl, { credentials: 'same-origin', cache: 'no-store' })
        .then(function (response) {
          if (response.status === 401) {
            if (props.onUnauthorized) props.onUnauthorized();
            throw new Error('Session expired');
          }
          if (!response.ok) throw new Error('Stream playlist unavailable (' + String(response.status) + ')');
          return response.json();
        })
        .then(function (payload: StreamsResponse) {
          if (cancelled) return;
          var list = payload && Array.isArray(payload.streams) ? payload.streams : [];
          var availableSources = payload && Array.isArray(payload.sources) ? payload.sources : [];
          setSources(availableSources);
          if (!selectedSource && payload.activeSource && availableSources.length > 0) setSelectedSource(payload.activeSource);
          setStreams(list);
          setStartIndex(0);
          if (list.length === 0 && availableSources.length > 0 && availableSources.every(function (source) { return !source.enabled; })) {
            setError('Enable an M3U source in Dashboard settings to load channels.');
          } else if (list.length === 0 && availableSources.length > 0) {
            setError('No compatible TV streams were found in this playlist.');
          }
        })
        .catch(function (fetchError) {
          if (cancelled || (fetchError && fetchError.name === 'AbortError')) return;
          setError(fetchError instanceof Error ? fetchError.message : 'Unable to load streams.');
        })
        .then(function () {
          if (!cancelled) setLoading(false);
        });
      return function () {
        cancelled = true;
      };
    },
    [props.isActive, retryKey, selectedSource]
  );

  useEffect(
    function () {
      if (!props.isActive || !rotate || streams.length <= pageSize) return;
      var timer = window.setInterval(function () {
        setStartIndex(function (current) {
          var next = current + pageSize;
          return next >= streams.length ? 0 : next;
        });
        setAudibleURL(null);
      }, STREAM_ROTATE_MS);
      return function () {
        window.clearInterval(timer);
      };
    },
    [props.isActive, rotate, streams.length, pageSize]
  );

  var visibleStreams = streams.slice(startIndex, startIndex + pageSize);
  var totalGroups = Math.max(1, Math.ceil(streams.length / pageSize));

  useEffect(
    function () {
      var grid = gridRef.current;
      if (!grid || !props.isActive || visibleStreams.length === 0) return;
      var observedGrid = grid;

      function updateGridLayout() {
        var width = observedGrid.clientWidth;
        var height = observedGrid.clientHeight;
        var count = visibleStreams.length;
        if (width <= 0 || height <= 0 || count <= 0) return;

        var gap = parseFloat(window.getComputedStyle(observedGrid).columnGap) || 0;
        var bestColumns = 1;
        var bestRows = count;
        var bestVideoScale = 0;
        for (var columns = 1; columns <= count; columns++) {
          var rows = Math.ceil(count / columns);
          var tileWidth = (width - gap * (columns - 1)) / columns;
          var tileHeight = (height - gap * (rows - 1)) / rows;
          // Pick the arrangement that gives every tile the largest 16:9 video area.
          var videoScale = Math.min(tileWidth / 16, tileHeight / 9);
          if (videoScale > bestVideoScale) {
            bestVideoScale = videoScale;
            bestColumns = columns;
            bestRows = rows;
          }
        }
        setGridLayout(function (current) {
          return current.columns === bestColumns && current.rows === bestRows
            ? current
            : { columns: bestColumns, rows: bestRows };
        });
      }

      var observer = new ResizeObserver(updateGridLayout);
      observer.observe(observedGrid);
      updateGridLayout();
      return function () { observer.disconnect(); };
    },
    [props.isActive, visibleStreams.length, startIndex, pageSize]
  );
  var currentGroup = Math.floor(startIndex / pageSize) + 1;

  function advanceGroup() {
    if (streams.length <= pageSize) return;
    setStartIndex(function (current) {
      var next = current + pageSize;
      return next >= streams.length ? 0 : next;
    });
    setAudibleURL(null);
  }

  function previousGroup() {
    if (streams.length <= pageSize) return;
    setStartIndex(function (current) {
      return current - pageSize < 0
        ? Math.floor((streams.length - 1) / pageSize) * pageSize
        : current - pageSize;
    });
    setAudibleURL(null);
  }

  function handleGridTouchStart(event: TouchEvent) {
    if (event.touches.length !== 1) {
      swipeStartRef.current = null;
      return;
    }
    swipeStartRef.current = { x: event.touches[0].clientX, y: event.touches[0].clientY };
  }

  function handleGridTouchEnd(event: TouchEvent) {
    var start = swipeStartRef.current;
    swipeStartRef.current = null;
    if (!start || event.changedTouches.length !== 1) return;
    var dx = event.changedTouches[0].clientX - start.x;
    var dy = event.changedTouches[0].clientY - start.y;
    if (Math.abs(dx) < 55 || Math.abs(dx) < Math.abs(dy) * 1.25 || streams.length <= pageSize) return;
    event.preventDefault();
    event.stopPropagation();
    suppressSwipeClickRef.current = true;
    window.setTimeout(function () { suppressSwipeClickRef.current = false; }, 500);
    if (dx < 0) advanceGroup();
    else previousGroup();
  }

  function handleGridClickCapture(event: MouseEvent) {
    if (!suppressSwipeClickRef.current) return;
    event.preventDefault();
    event.stopPropagation();
    suppressSwipeClickRef.current = false;
  }

  function handleQualityChange(event: Event) {
    var select = event.currentTarget as HTMLSelectElement;
    setQuality(select.value);
    setAudibleURL(null);
  }

  function toggleStreamSound(url: string, audible: boolean) {
    setAudibleURL(audible ? url : null);
  }

  return (
    <main class="live-streams-page">
      <header class="live-streams-header">
        <div class="live-streams-heading">
          <div class="live-streams-eyebrow">GLANCE · LIVE TV</div>
          <h1>Live streams</h1>
          <p>
            {streams.length > 0
              ? String(pageSize) + ' channels at once · group ' + String(currentGroup) + ' of ' + String(totalGroups)
              : sources.length > 0 ? 'Channels from your configured M3U playlist' : 'Portuguese TV channels from the M3UPT playlist'}
          </p>
        </div>
        <div class="live-streams-controls">
          {sources.filter(function (source) { return source.enabled && source.configured; }).length > 1 ? (
            <label class="live-stream-quality">
              <span>Playlist</span>
              <select value={selectedSource} onChange={function (event) { setStreams([]); setSelectedSource((event.currentTarget as HTMLSelectElement).value); setAudibleURL(null); }} aria-label="M3U playlist">
                {sources.filter(function (source) { return source.enabled && source.configured; }).map(function (source) {
                  return <option value={source.id}>{source.name}</option>;
                })}
              </select>
            </label>
          ) : null}
          <label class="live-stream-quality">
            <span>Quality</span>
            <select value={quality} onChange={handleQualityChange} aria-label="Stream quality">
              <option value="auto">Auto</option>
              <option value="240p">240p</option>
              <option value="360p">360p</option>
              <option value="480p">480p</option>
              <option value="720p">720p</option>
            </select>
          </label>
          {streams.length > 0 && pageSize < MAX_STREAMS_PER_PAGE ? (
            <button
              type="button"
              class="live-stream-control live-stream-next"
              onClick={function () {
                setPageSize(Math.min(pageSize + STREAMS_PAGE_STEP, MAX_STREAMS_PER_PAGE));
                setStartIndex(0);
                setAudibleURL(null);
              }}
            >
              Show more · {String(Math.min(pageSize + STREAMS_PAGE_STEP, MAX_STREAMS_PER_PAGE))}/20
            </button>
          ) : null}
          {pageSize > DEFAULT_STREAMS_PER_PAGE ? (
            <button
              type="button"
              class="live-stream-control"
              onClick={function () {
                setPageSize(Math.max(pageSize - STREAMS_PAGE_STEP, DEFAULT_STREAMS_PER_PAGE));
                setStartIndex(0);
                setAudibleURL(null);
              }}
            >
              Show fewer
            </button>
          ) : null}
          {streams.length > pageSize ? (
            <>
              <button
                type="button"
                class="live-stream-control"
                onClick={function () { setRotate(!rotate); }}
                aria-pressed={rotate}
              >
                {rotate ? 'Pause rotation' : 'Resume rotation'}
              </button>
              <button type="button" class="live-stream-control" onClick={previousGroup}>
                <span aria-hidden="true">←</span> Previous group
              </button>
              <button type="button" class="live-stream-control live-stream-next" onClick={advanceGroup}>
                Next group <span aria-hidden="true">→</span>
              </button>
            </>
          ) : null}
          {error ? (
            <button type="button" class="live-stream-control" onClick={function () { setRetryKey(retryKey + 1); }}>
              Retry
            </button>
          ) : null}
        </div>
      </header>

      {loading && streams.length === 0 ? (
        <div class="live-streams-message" role="status">Loading the M3U channel list…</div>
      ) : error && streams.length === 0 ? (
        <div class="live-streams-message live-streams-error" role="alert">
          <span>{error}</span>
          <button type="button" class="live-stream-control" onClick={function () { setRetryKey(retryKey + 1); }}>Retry</button>
        </div>
      ) : streams.length === 0 ? (
        <div class="live-streams-message" role="status">
          <span>No channels loaded.</span>
          <button type="button" class="live-stream-control" onClick={function () { setRetryKey(retryKey + 1); }}>
            Retry channel list
          </button>
        </div>
      ) : (
        <section
          ref={gridRef}
          class="live-stream-grid"
          style={{
            gridTemplateColumns: 'repeat(' + String(gridLayout.columns) + ', minmax(0, 1fr))',
            gridTemplateRows: 'repeat(' + String(gridLayout.rows) + ', minmax(0, 1fr))',
          }}
          aria-label="Live video streams"
          onTouchStart={handleGridTouchStart}
          onTouchEnd={handleGridTouchEnd}
          onClickCapture={handleGridClickCapture}
        >
          {visibleStreams.map(function (stream) {
            return (
              <LiveStreamTile
                key={stream.name}
                stream={stream.qualities && stream.qualities[quality]
                  ? Object.assign({}, stream, { url: stream.qualities[quality] })
                  : stream}
                isActive={props.isActive}
                audible={audibleURL === (stream.qualities && stream.qualities[quality] ? stream.qualities[quality] : stream.url)}
                pageSize={pageSize}
                quality={quality}
                onToggleSound={toggleStreamSound}
                onRefresh={function () { setRetryKey(retryKey + 1); }}
              />
            );
          })}
        </section>
      )}

      <footer class="live-streams-footer">
        <span>
          {pageSize > 8
            ? 'Swipe left/right or use the group buttons to browse. Many live feeds can overload your phone or network.'
            : 'Swipe left/right or use the group buttons to browse. Autoplay is muted; use a tile’s speaker button to hear one stream.'}
        </span>
        {sources.length === 0 ? <a href="https://github.com/LITUATUI/M3UPT" target="_blank" rel="noopener noreferrer">M3UPT playlist</a> : <span>Playlist URLs are private to your account.</span>}
      </footer>
    </main>
  );
}
