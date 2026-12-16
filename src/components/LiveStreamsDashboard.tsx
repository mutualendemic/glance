import { useEffect, useRef, useState } from 'preact/hooks';
import { readStorageJSON, removeStorageKeys, writeStorageJSON } from '../utils/storage';
import type Hls from 'hls.js';
import type { MediaPlayerClass } from 'dashjs';

var STREAMS_API_URL = '/api/streams';
var DEFAULT_STREAMS_PER_PAGE = 4;
var STREAMS_TILE_COUNT_KEY = 'glance-m3u-tile-count-v1';
var STREAMS_AUTO_ROTATE_KEY = 'glance-m3u-auto-rotate-v1';
var STREAMS_MIN_PANEL_ROTATE_MS = 6000;
var DEFAULT_STREAMS_SLIDE_SECONDS = 30;
var STREAM_STATUS_CACHE_PREFIX = 'glance-m3u-preflight-v1:';
var STREAM_STATUS_TTL_MS = 24 * 60 * 60 * 1000;
var STREAM_STATUS_CACHE_LIMIT = 4000;

interface StreamStatusEntry { available: boolean; checkedAt: number; }
type StreamStatusCache = Record<string, StreamStatusEntry>;

function streamStatusCacheKey(sourceID: string): string {
  return STREAM_STATUS_CACHE_PREFIX + (sourceID || 'server');
}

function streamFingerprint(url: string): string {
  var hash = 2166136261;
  for (var i = 0; i < url.length; i++) {
    hash ^= url.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return (hash >>> 0).toString(16);
}

function readStreamStatusCache(sourceID: string): StreamStatusCache {
  var stored = readStorageJSON<StreamStatusCache>(streamStatusCacheKey(sourceID));
  if (!stored || typeof stored !== 'object' || Array.isArray(stored)) return {};
  var now = Date.now();
  var result: StreamStatusCache = {};
  var saved = stored;
  Object.keys(saved).forEach(function (key) {
    var entry = saved[key];
    if (!entry || typeof entry.available !== 'boolean' || !Number.isFinite(entry.checkedAt) || now - entry.checkedAt >= STREAM_STATUS_TTL_MS) return;
    result[key] = entry;
  });
  return result;
}

function saveStreamStatusCache(sourceID: string, cache: StreamStatusCache): void {
  var keys = Object.keys(cache);
  if (keys.length > STREAM_STATUS_CACHE_LIMIT) {
    keys.sort(function (a, b) { return cache[b].checkedAt - cache[a].checkedAt; });
    var trimmed: StreamStatusCache = {};
    keys.slice(0, STREAM_STATUS_CACHE_LIMIT).forEach(function (key) { trimmed[key] = cache[key]; });
    cache = trimmed;
  }
  writeStorageJSON(streamStatusCacheKey(sourceID), cache);
}

interface LiveStream {
  name: string;
  url: string;
  logo?: string;
  format?: 'hls' | 'dash' | 'drm';
  externalUrl?: string;
  clearKeys?: { [keyId: string]: string };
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
  slideIntervalSeconds?: number;
  rotationPaused?: boolean;
  onUnauthorized?: () => void;
}

var STREAM_PROBE_CONCURRENCY = 4;
var STREAM_PROBE_TIMEOUT_MS = 5000;
var STREAM_DASH_PROBE_TIMEOUT_MS = 2500;
var DASH_PLAYBACK_START_TIMEOUT_MS = 5000;
var STREAM_PROBE_MAX_MANIFEST_CHARS = 1024 * 1024;

function createProbeRequest(parentSignal: AbortSignal) {
  var controller = new AbortController();
  var abortFromParent = function () { controller.abort(); };
  parentSignal.addEventListener('abort', abortFromParent);
  if (parentSignal.aborted) controller.abort();
  var timeout = window.setTimeout(function () { controller.abort(); }, STREAM_PROBE_TIMEOUT_MS);
  return {
    signal: controller.signal,
    cleanup: function () {
      window.clearTimeout(timeout);
      parentSignal.removeEventListener('abort', abortFromParent);
    },
  };
}

async function readProbeManifestBody(response: Response): Promise<string | null> {
  var contentLength = Number(response.headers.get('Content-Length'));
  if (Number.isFinite(contentLength) && contentLength > STREAM_PROBE_MAX_MANIFEST_CHARS) {
    if (response.body) void response.body.cancel().catch(function () {});
    return null;
  }
  if (!response.body) {
    var plainBody = await response.text();
    return plainBody.length <= STREAM_PROBE_MAX_MANIFEST_CHARS ? plainBody : null;
  }

  var reader = response.body.getReader();
  var decoder = new TextDecoder();
  var body = '';
  try {
    while (true) {
      var chunk = await reader.read();
      if (chunk.done) break;
      body += decoder.decode(chunk.value, { stream: true });
      if (body.length > STREAM_PROBE_MAX_MANIFEST_CHARS) {
        void reader.cancel().catch(function () {});
        return null;
      }
    }
    body += decoder.decode();
    return body.length <= STREAM_PROBE_MAX_MANIFEST_CHARS ? body : null;
  } catch (_error) {
    void reader.cancel().catch(function () {});
    return null;
  }
}

async function fetchProbeManifest(url: string, parentSignal: AbortSignal): Promise<string | null> {
  var request = createProbeRequest(parentSignal);
  try {
    var response = await fetch(url, {
      method: 'GET',
      mode: 'cors',
      credentials: 'omit',
      cache: 'no-store',
      referrerPolicy: 'no-referrer',
      signal: request.signal,
    });
    if (!response.ok) {
      if (response.body) void response.body.cancel().catch(function () {});
      return null;
    }
    return await readProbeManifestBody(response);
  } catch (_error) {
    return null;
  } finally {
    request.cleanup();
  }
}

async function probeDirectResource(url: string, parentSignal: AbortSignal): Promise<boolean> {
  var request = createProbeRequest(parentSignal);
  try {
    var response = await fetch(url, {
      method: 'GET',
      mode: 'cors',
      credentials: 'omit',
      cache: 'no-store',
      referrerPolicy: 'no-referrer',
      headers: { Range: 'bytes=0-0' },
      signal: request.signal,
    });
    if (response.body) void response.body.cancel().catch(function () {});
    return response.ok;
  } catch (_error) {
    return false;
  } finally {
    request.cleanup();
  }
}

function resolveProbeURL(reference: string, baseURL: string): string | null {
  try {
    return new URL(reference.trim(), baseURL).toString();
  } catch (_error) {
    return null;
  }
}

function firstHLSReferences(body: string, baseURL: string) {
  var lines = body.split(/\r?\n/).map(function (line) { return line.trim(); });
  var variants: string[] = [];
  var segments: string[] = [];
  var keys: string[] = [];
  for (var index = 0; index < lines.length; index++) {
    var line = lines[index];
    if (line.indexOf('#EXT-X-STREAM-INF:') === 0) {
      for (var variantIndex = index + 1; variantIndex < lines.length; variantIndex++) {
        if (lines[variantIndex] && lines[variantIndex].charAt(0) !== '#') {
          var variantURL = resolveProbeURL(lines[variantIndex], baseURL);
          if (variantURL) variants.push(variantURL);
          break;
        }
      }
    } else if (line.indexOf('#EXT-X-KEY:') === 0 && !/METHOD=NONE/i.test(line)) {
      var keyMatch = line.match(/URI="([^"]+)"/i);
      if (keyMatch) {
        var keyURL = resolveProbeURL(keyMatch[1], baseURL);
        if (keyURL) keys.push(keyURL);
      }
    } else if (line && line.charAt(0) !== '#') {
      var segmentURL = resolveProbeURL(line, baseURL);
      if (segmentURL) segments.push(segmentURL);
    }
  }
  return { variants: variants, keys: keys, segments: segments };
}

async function probeHLS(url: string, parentSignal: AbortSignal, depth: number): Promise<boolean> {
  if (depth > 3 || parentSignal.aborted) return false;
  var body = await fetchProbeManifest(url, parentSignal);
  if (!body || body.indexOf('#EXTM3U') < 0) return false;
  var refs = firstHLSReferences(body, url);
  if (refs.variants.length > 0) {
    for (var index = 0; index < Math.min(refs.variants.length, 4); index++) {
      if (await probeHLS(refs.variants[index], parentSignal, depth + 1)) return true;
    }
    return false;
  }
  if (refs.segments.length === 0) return false;
  if (refs.keys.length > 0 && !(await probeDirectResource(refs.keys[0], parentSignal))) return false;
  return probeDirectResource(refs.segments[0], parentSignal);
}

function firstDASHResource(body: string, manifestURL: string): string | null {
  var documentXML = new DOMParser().parseFromString(body, 'application/xml');
  if (documentXML.querySelector('parsererror')) return null;
  var baseElement = documentXML.querySelector('BaseURL');
  var baseURL = resolveProbeURL(baseElement && baseElement.textContent ? baseElement.textContent : '.', manifestURL) || manifestURL;
  var template = documentXML.querySelector('SegmentTemplate[media]');
  if (template) {
    var media = template.getAttribute('media') || '';
    var representation = template.closest('Representation') || documentXML.querySelector('Representation');
    var representationID = representation ? representation.getAttribute('id') || '' : '';
    var bandwidth = representation ? representation.getAttribute('bandwidth') || '' : '';
    var startNumber = template.getAttribute('startNumber') || '1';
    var timeline = template.querySelector('SegmentTimeline > S');
    var firstTime = timeline ? timeline.getAttribute('t') || '0' : '0';
    media = media
      .replace(/\$RepresentationID\$/g, representationID)
      .replace(/\$Bandwidth\$/g, bandwidth)
      .replace(/\$Number(?:%0\d+d)?\$/g, startNumber)
      .replace(/\$Time\$/g, firstTime)
      .replace(/\$\$/g, '$');
    if (media && media.indexOf('$') < 0) return resolveProbeURL(media, baseURL);
  }
  var segment = documentXML.querySelector('SegmentURL[media]');
  if (segment) return resolveProbeURL(segment.getAttribute('media') || '', baseURL);
  return null;
}

async function probeDASH(url: string, parentSignal: AbortSignal): Promise<boolean> {
  var controller = new AbortController();
  var abortFromParent = function () { controller.abort(); };
  parentSignal.addEventListener('abort', abortFromParent);
  if (parentSignal.aborted) controller.abort();
  var timeout = window.setTimeout(function () { controller.abort(); }, STREAM_DASH_PROBE_TIMEOUT_MS);
  try {
    var body = await fetchProbeManifest(url, controller.signal);
    if (!body || body.indexOf('<MPD') < 0 || controller.signal.aborted) return false;
    var resourceURL = firstDASHResource(body, url);
    return resourceURL ? probeDirectResource(resourceURL, controller.signal) : false;
  } finally {
    window.clearTimeout(timeout);
    parentSignal.removeEventListener('abort', abortFromParent);
  }
}

function preflightDirectStream(stream: LiveStream, signal: AbortSignal): Promise<boolean> {
  if (stream.format === 'drm' && (!stream.clearKeys || Object.keys(stream.clearKeys).length === 0)) return Promise.resolve(false);
  var isDASH = stream.format === 'dash' || stream.format === 'drm' || /\.mpd(?:$|[?#])/i.test(stream.url);
  return isDASH ? probeDASH(stream.url, signal) : probeHLS(stream.url, signal, 0);
}

interface LiveStreamTileProps {
  stream: LiveStream;
  isActive: boolean;
  audible: boolean;
  pageSize: number;
  onToggleSound: (url: string, audible: boolean) => void;
  onRefresh: () => void;
  onUnavailable: (url: string) => void;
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
        props.onUnavailable(props.stream.url);
        return;
      }
      var mediaElement = video;
      var hls: Hls | null = null;
      var dashPlayer: MediaPlayerClass | null = null;
      var alive = true;
      var nativePlayback = false;
      var hlsStarted = false;
      var dashStarted = false;
      var dashStartupTimeout: number | null = null;

      function clearDashStartupTimeout() {
        if (dashStartupTimeout !== null) {
          window.clearTimeout(dashStartupTimeout);
          dashStartupTimeout = null;
        }
      }
      mediaElement.muted = !props.audible;
      mediaElement.defaultMuted = !props.audible;
      mediaElement.autoplay = true;
      mediaElement.playsInline = true;
      mediaElement.preload = 'auto';
      setStatus('Connecting');

      function markPlaying() {
        if (!alive) return;
        setIsPaused(false);
        // DASH can report playback before any frame decodes, so only real
        // picture dimensions stop the fail-fast watchdog.
        if (mediaElement.videoWidth > 0) {
          clearDashStartupTimeout();
          setStatus('LIVE ' + String(mediaElement.videoWidth) + '×' + String(mediaElement.videoHeight));
          return;
        }
        setStatus('Playing · waiting for picture');
      }
      function markVideoFrame() {
        if (!alive || mediaElement.videoWidth <= 0) return;
        clearDashStartupTimeout();
        setStatus('LIVE ' + String(mediaElement.videoWidth) + '×' + String(mediaElement.videoHeight));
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
        clearDashStartupTimeout();
        if (nativePlayback && !hlsStarted) {
          nativePlayback = false;
          startHlsPlayback();
        } else {
          setStatus(detail ? 'Unavailable: ' + detail : 'Unavailable');
          props.onUnavailable(props.stream.url);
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
        dashStartupTimeout = window.setTimeout(function () {
          dashStartupTimeout = null;
          if (!alive) return;
          if (mediaElement.videoWidth > 0) return;
          markFailed('DASH playback timed out');
        }, DASH_PLAYBACK_START_TIMEOUT_MS);
        import('dashjs')
          .then(function (dashModule) {
            if (!alive) return;
            if (!dashModule.supportsMediaSource()) {
              setStatus('DASH unsupported');
              props.onUnavailable(props.stream.url);
              return;
            }
            dashPlayer = dashModule.MediaPlayer().create();
            if (props.stream.clearKeys && Object.keys(props.stream.clearKeys).length > 0) {
              dashPlayer.setProtectionData({
                'org.w3.clearkey': { clearkeys: props.stream.clearKeys },
              });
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
            if (alive) {
              setStatus('DASH unavailable');
              props.onUnavailable(props.stream.url);
            }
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
              props.onUnavailable(props.stream.url);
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
            if (alive) {
              setStatus('HLS unavailable');
              props.onUnavailable(props.stream.url);
            }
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
        if (dashStartupTimeout !== null) window.clearTimeout(dashStartupTimeout);
        if (hls) hls.destroy();
        if (dashPlayer) dashPlayer.destroy();
        mediaElement.pause();
        mediaElement.removeAttribute('src');
        mediaElement.load();
      };
    },
    [props.stream.url, props.isActive, retryKey]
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
  var _probeProgressState = useState({ done: 0, total: 0 });
  var probeProgress = _probeProgressState[0];
  var setProbeProgress = _probeProgressState[1];
  var _errorState = useState<string | null>(null);
  var error = _errorState[0];
  var setError = _errorState[1];
  var _startState = useState(0);
  var startIndex = _startState[0];
  var setStartIndex = _startState[1];
  var _pageSizeState = useState<number>(function () {
    var saved = readStorageJSON<number>(STREAMS_TILE_COUNT_KEY);
    return saved === 4 || saved === 8 || saved === 12 || saved === 16 || saved === 20 ? saved : DEFAULT_STREAMS_PER_PAGE;
  });
  var pageSize = _pageSizeState[0];
  var setPageSize = _pageSizeState[1];
  var _autoRotateState = useState<boolean>(function () {
    return readStorageJSON<boolean>(STREAMS_AUTO_ROTATE_KEY) !== false;
  });
  var autoRotate = _autoRotateState[0];
  var setAutoRotate = _autoRotateState[1];
  var _rotationTickState = useState(0);
  var rotationTick = _rotationTickState[0];
  var setRotationTick = _rotationTickState[1];
  var _audibleState = useState<string | null>(null);
  var audibleURL = _audibleState[0];
  var setAudibleURL = _audibleState[1];
  var _retryState = useState(0);
  var retryKey = _retryState[0];
  var setRetryKey = _retryState[1];
  var swipeStartRef = useRef<{ x: number; y: number } | null>(null);
  var lastRetryHandledRef = useRef(0);
  // Streams that failed playback stay hidden even while probes keep re-emitting the list.
  var hiddenStreamURLsRef = useRef<{ [url: string]: boolean }>({});
  // Confirmed streams keep their first position; new confirmations are appended so tiles never reshuffle.
  var confirmedOrderRef = useRef<string[]>([]);
  var suppressSwipeClickRef = useRef(false);
  var gridRef = useRef<HTMLElement>(null);
  var _gridLayoutState = useState({ columns: 2, rows: 2 });
  var gridLayout = _gridLayoutState[0];
  var setGridLayout = _gridLayoutState[1];

  var streamLoadKeyRef = useRef('');
  useEffect(
    function () {
      if (!props.isActive) return;
      // Load once per source/retry; revisiting the slide must not blank the grid or reset the panel.
      var loadKey = String(selectedSource || '') + '|' + String(retryKey);
      if (streamLoadKeyRef.current === loadKey) return;
      streamLoadKeyRef.current = loadKey;
      var cancelled = false;
      var finished = false;
      var forceRecheck = retryKey > lastRetryHandledRef.current;
      if (forceRecheck) lastRetryHandledRef.current = retryKey;
      var previouslyConfirmed: { [url: string]: boolean } = {};
      if (forceRecheck) {
        streams.forEach(function (stream) { previouslyConfirmed[stream.url] = true; });
      }
      hiddenStreamURLsRef.current = {};
      if (!forceRecheck) confirmedOrderRef.current = [];
      var probeController = new AbortController();
      setLoading(true);
      setError(null);
      if (!forceRecheck) setStreams([]);
      setProbeProgress({ done: 0, total: 0 });
      var requestParams = new URLSearchParams();
      if (selectedSource) requestParams.set('source_id', selectedSource);
      if (forceRecheck) requestParams.set('refresh', '1');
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
          if (!selectedSource && payload.activeSource && availableSources.length > 0) {
            setSelectedSource(payload.activeSource);
            return;
          }
          setStartIndex(0);
          if (list.length === 0) {
            setStreams([]);
            if (availableSources.length > 0 && availableSources.every(function (source) { return !source.enabled; })) {
              setError('Enable an M3U source in Dashboard settings to load channels.');
            } else {
              setError('No compatible TV streams were found in this playlist.');
            }
            return;
          }

          var cacheSource = selectedSource || payload.activeSource || 'server';
          if (forceRecheck) removeStorageKeys([streamStatusCacheKey(cacheSource)]);
          var cache = forceRecheck ? {} : readStreamStatusCache(cacheSource);
          var results = new Array<boolean>(list.length).fill(false);
          var settled = new Array<boolean>(list.length).fill(false);
          var pending: number[] = [];
          var checked = 0;
          list.forEach(function (stream, index) {
            var cached = cache[streamFingerprint(stream.url)];
            if (cached && Date.now() - cached.checkedAt < STREAM_STATUS_TTL_MS) {
              results[index] = cached.available;
              settled[index] = true;
              checked += 1;
            } else {
              pending.push(index);
            }
          });
          function currentlyAvailableStreams() {
            var hidden = hiddenStreamURLsRef.current;
            var byURL: { [url: string]: LiveStream } = {};
            list.forEach(function (stream) { byURL[stream.url] = stream; });
            var seen: { [url: string]: boolean } = {};
            // Keep the existing confirmed order, dropping hidden or vanished streams.
            var nextOrder = confirmedOrderRef.current.filter(function (url) {
              if (!byURL[url] || hidden[url] || seen[url]) return false;
              seen[url] = true;
              return true;
            });
            // Append newly confirmed streams after the already validated ones.
            list.forEach(function (stream, index) {
              if (seen[stream.url] || hidden[stream.url]) return;
              if (!results[index] && (settled[index] || !previouslyConfirmed[stream.url])) return;
              seen[stream.url] = true;
              nextOrder.push(stream.url);
            });
            confirmedOrderRef.current = nextOrder;
            return nextOrder.map(function (url) { return byURL[url]; });
          }
          setProbeProgress({ done: checked, total: list.length });
          setStreams(currentlyAvailableStreams());
          if (pending.length === 0) {
            if (!results.some(function (available) { return available; })) {
              setError('No streams passed the browser availability check. Failed, CORS-blocked, and timed-out streams are hidden.');
            }
            return;
          }
          var nextIndex = 0;
          async function probeWorker() {
            while (!cancelled) {
              var queueIndex = nextIndex;
              nextIndex += 1;
              if (queueIndex >= pending.length) return;
              var index = pending[queueIndex];
              var available = false;
              try {
                available = await preflightDirectStream(list[index], probeController.signal);
              } catch (_probeError) {
                available = false;
              }
              if (cancelled) return;
              results[index] = available;
              settled[index] = true;
              cache[streamFingerprint(list[index].url)] = { available: available, checkedAt: Date.now() };
              saveStreamStatusCache(selectedSource || payload.activeSource || 'server', cache);
              checked += 1;
              setProbeProgress({ done: checked, total: list.length });
              setStreams(currentlyAvailableStreams());
            }
          }
          var workers = [];
          for (var workerIndex = 0; workerIndex < Math.min(STREAM_PROBE_CONCURRENCY, pending.length); workerIndex++) {
            workers.push(probeWorker());
          }
          return Promise.all(workers).then(function () {
            if (!cancelled && !results.some(function (available) { return available; })) {
              setError('No streams passed the browser availability check. Failed, CORS-blocked, and timed-out streams are hidden.');
            }
          });
        })
        .catch(function (fetchError) {
          if (cancelled || (fetchError && fetchError.name === 'AbortError')) return;
          setError(fetchError instanceof Error ? fetchError.message : 'Unable to load streams.');
        })
        .then(function () {
          if (!cancelled) {
            finished = true;
            setLoading(false);
          }
        });
      return function () {
        cancelled = true;
        probeController.abort();
        if (!finished) streamLoadKeyRef.current = '';
      };
    },
    [props.isActive, retryKey, selectedSource]
  );

  var visibleStreams = streams.slice(startIndex, startIndex + pageSize);
  var totalGroups = Math.max(1, Math.ceil(streams.length / pageSize));
  // If the confirmed list shrinks, keep the panel in range instead of jumping back to the first one.
  useEffect(
    function () {
      setStartIndex(function (current) {
        var lastStart = Math.max(0, Math.ceil(streams.length / pageSize) - 1) * pageSize;
        return current > lastStart ? lastStart : current;
      });
    },
    [streams.length, pageSize]
  );
  var groupDots: number[] = [];
  for (var dotIndex = 0; dotIndex < totalGroups; dotIndex++) groupDots.push(dotIndex);
  // Fit every panel into the time the streams slide stays on screen, with a floor so
  // large playlists still show each panel long enough to read.
  var slideSeconds = props.slideIntervalSeconds && props.slideIntervalSeconds > 0 ? props.slideIntervalSeconds : DEFAULT_STREAMS_SLIDE_SECONDS;
  // Rotate at most 3 panels per slide visit so the panels change slower and every
  // panel gets roughly a third of the slide duration on screen (minimum 6s).
  var panelsPerSlide = Math.max(1, Math.min(3, totalGroups));
  var panelRotateMs = Math.max(STREAMS_MIN_PANEL_ROTATE_MS, Math.round((slideSeconds * 1000) / panelsPerSlide));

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

  // Auto-rotate between grid panels; any manual navigation restarts the timer.
  useEffect(
    function () {
      if (!props.isActive || props.rotationPaused || !autoRotate || totalGroups <= 1) return;
      var timer = window.setTimeout(function () { advanceGroup(); }, panelRotateMs);
      return function () { window.clearTimeout(timer); };
    },
    [props.isActive, props.rotationPaused, autoRotate, totalGroups, startIndex, pageSize, rotationTick, panelRotateMs]
  );
  var currentGroup = Math.floor(startIndex / pageSize) + 1;

  function advanceGroup() {
    if (streams.length <= pageSize) return;
    setStartIndex(function (current) {
      var next = current + pageSize;
      return next >= streams.length ? 0 : next;
    });
    setAudibleURL(null);
    setRotationTick(function (current) { return current + 1; });
  }

  function previousGroup() {
    if (streams.length <= pageSize) return;
    setStartIndex(function (current) {
      return current - pageSize < 0
        ? Math.floor((streams.length - 1) / pageSize) * pageSize
        : current - pageSize;
    });
    setAudibleURL(null);
    setRotationTick(function (current) { return current + 1; });
  }

  function goToGroup(groupIndex: number) {
    if (groupIndex < 0 || groupIndex >= totalGroups) return;
    setStartIndex(groupIndex * pageSize);
    setAudibleURL(null);
    setRotationTick(function (current) { return current + 1; });
  }

  function toggleAutoRotate() {
    var next = !autoRotate;
    setAutoRotate(next);
    writeStorageJSON(STREAMS_AUTO_ROTATE_KEY, next);
    setRotationTick(function (current) { return current + 1; });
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

  function handleTileCountChange(event: Event) {
    var count = Number((event.currentTarget as HTMLSelectElement).value);
    if ([4, 8, 12, 16, 20].indexOf(count) < 0) return;
    setPageSize(count);
    setStartIndex(0);
    writeStorageJSON(STREAMS_TILE_COUNT_KEY, count);
  }

  function toggleStreamSound(url: string, audible: boolean) {
    setAudibleURL(audible ? url : null);
  }

  function hideUnavailableStream(url: string) {
    hiddenStreamURLsRef.current[url] = true;
    var cache = readStreamStatusCache(selectedSource || 'server');
    cache[streamFingerprint(url)] = { available: false, checkedAt: Date.now() };
    saveStreamStatusCache(selectedSource || 'server', cache);
    setStreams(function (current) { return current.filter(function (stream) { return stream.url !== url; }); });
    setAudibleURL(function (current) { return current === url ? null : current; });
  }

  return (
    <main class="live-streams-page">
      <header class="live-streams-header">
        <div class="live-streams-heading">
          <div class="live-streams-eyebrow">GLANCE · LIVE TV</div>
          <h1>Live streams</h1>
          <p>
            {probeProgress.total > 0
              ? loading
                ? 'Browser status check ' + String(probeProgress.done) + '/' + String(probeProgress.total) + ' · ' + String(streams.length) + ' confirmed'
                : String(streams.length) + ' streams confirmed · ' + String(probeProgress.total - streams.length) + ' hidden after browser checks'
              : streams.length > 0
                ? String(pageSize) + ' channels at once'
                : sources.length > 0 ? 'Channels from your configured M3U playlist' : 'Portuguese TV channels from the M3UPT playlist'}
          </p>
        </div>
        <div class="live-streams-controls">
          <label class="live-stream-quality">
            <span>Tiles</span>
            <select value={pageSize} onChange={handleTileCountChange} aria-label="Number of M3U tiles to display">
              {[4, 8, 12, 16, 20].map(function (count) { return <option value={count}>{count}</option>; })}
            </select>
          </label>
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
          {streams.length > 0 ? (
            <div class="live-stream-pager" role="group" aria-label="Stream grid panels" data-stream-nav="true">
              <button
                type="button"
                class="live-stream-pager-arrow"
                onClick={previousGroup}
                disabled={totalGroups <= 1}
                aria-label="Previous stream panel"
              >‹</button>
              <span class="live-stream-group-number" aria-live="polite">
                Group {String(currentGroup)} / {String(totalGroups)}
              </span>
              <button
                type="button"
                class="live-stream-pager-arrow"
                onClick={advanceGroup}
                disabled={totalGroups <= 1}
                aria-label="Next stream panel"
              >›</button>
              {totalGroups > 1 && totalGroups <= 12 ? (
                <div class="live-stream-pager-dots">
                  {groupDots.map(function (groupIndex) {
                    return (
                      <button
                        type="button"
                        class={groupIndex === currentGroup - 1 ? 'live-stream-pager-dot live-stream-pager-dot-active' : 'live-stream-pager-dot'}
                        onClick={function () { goToGroup(groupIndex); }}
                        aria-label={'Show stream panel ' + String(groupIndex + 1)}
                        aria-current={groupIndex === currentGroup - 1 ? 'true' : 'false'}
                      />
                    );
                  })}
                </div>
              ) : null}
            </div>
          ) : null}
          {totalGroups > 1 ? (
            <button
              type="button"
              class={autoRotate ? 'live-stream-control live-stream-control-active' : 'live-stream-control'}
              data-stream-nav="true"
              onClick={toggleAutoRotate}
              aria-pressed={autoRotate}
              title={autoRotate ? 'Pause panel rotation' : 'Auto-rotate panels'}
            >
              {autoRotate ? 'Pause rotation' : 'Auto-rotate'}
            </button>
          ) : null}
          <button
            type="button"
            class="live-stream-control"
            disabled={loading}
            onClick={function () { setRetryKey(retryKey + 1); }}
          >
            {loading ? 'Checking…' : 'Recheck streams'}
          </button>
          {error ? (
            <button type="button" class="live-stream-control" onClick={function () { setRetryKey(retryKey + 1); }}>
              Retry
            </button>
          ) : null}
        </div>
      </header>

      {loading && streams.length === 0 ? (
        <div class="live-streams-message" role="status">
          {probeProgress.total > 0
            ? 'Checking browser status for M3U streams: ' + String(probeProgress.done) + '/' + String(probeProgress.total) + '. Only confirmed streams are shown.'
            : 'Loading the M3U channel list…'}
        </div>
      ) : error && streams.length === 0 ? (
        <div class="live-streams-message live-streams-error" role="alert">
          <span>{error}</span>
          <button type="button" class="live-stream-control" onClick={function () { setRetryKey(retryKey + 1); }}>Retry</button>
        </div>
      ) : streams.length === 0 ? (
        <div class="live-streams-message" role="status">
          <span>{probeProgress.total > 0 ? 'No playable channels remain; failed or unverified streams are hidden.' : 'No channels loaded.'}</span>
          <button type="button" class="live-stream-control" onClick={function () { setRetryKey(retryKey + 1); }}>
            Retry channel list
          </button>
        </div>
      ) : (
        <section
          ref={gridRef}
          class="live-stream-grid"
          data-stream-nav="true"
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
                stream={stream}
                isActive={props.isActive}
                audible={audibleURL === stream.url}
                pageSize={pageSize}
                onToggleSound={toggleStreamSound}
                onRefresh={function () { setRetryKey(retryKey + 1); }}
                onUnavailable={hideUnavailableStream}
              />
            );
          })}
        </section>
      )}

      <footer class="live-streams-footer">
        <span>Swipe the stream grid to browse groups. Autoplay is muted; use a tile’s speaker button to hear one stream.</span>
        <span>Only browser-confirmed streams are shown; streams that fail playback, are CORS-blocked, or time out are hidden.</span>
        {sources.length === 0 ? <a href="https://github.com/LITUATUI/M3UPT" target="_blank" rel="noopener noreferrer">M3UPT playlist</a> : <span>Playlist URLs are private to your account.</span>}
      </footer>
    </main>
  );
}
