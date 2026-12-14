import { useEffect, useRef, useState } from 'preact/hooks';
import type Hls from 'hls.js';
import { readStorageJSON, writeStorageJSON } from '../utils/storage';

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

interface XtreamSourceStatus { id: string; name: string; enabled: boolean; configured: boolean; }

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
  return programs.slice(0, 6).filter(function (program) {
    return Boolean(program && typeof program === 'object');
  }).map(function (program, index) {
    return {
      title: String(program.title || '').slice(0, 120),
      description: index === 0 && program.description ? String(program.description).slice(0, 160) : undefined,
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
  return new Intl.DateTimeFormat('pt-PT', { hour: '2-digit', minute: '2-digit' }).format(new Date(timestamp));
}

function findCurrentProgram(programs: XtreamProgram[], now: number): XtreamProgram | undefined {
  return programs.find(function (program) {
    var start = programTimestamp(program, true);
    var end = programTimestamp(program, false);
    return start > 0 && end > start && now >= start && now < end;
  });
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
  var _messageState = useState('');
  var message = _messageState[0];
  var setMessage = _messageState[1];
  var _videoStatusState = useState('Choose a channel');
  var videoStatus = _videoStatusState[0];
  var setVideoStatus = _videoStatusState[1];
  var _mutedState = useState(true);
  var muted = _mutedState[0];
  var setMuted = _mutedState[1];
  var videoRef = useRef<HTMLVideoElement>(null);

  function apiGet<T>(params: { [key: string]: string }): Promise<T> {
    var requestParams = Object.assign({}, params);
    if (selectedSource && params.action !== 'status') requestParams.source_id = selectedSource;
    var query = new URLSearchParams(requestParams);
    return fetch(XTREAM_API_URL + '?' + query.toString(), { credentials: 'same-origin' }).then(function (response) {
      if (response.status === 401) {
        if (props.onUnauthorized) props.onUnauthorized();
        throw new Error('Session expired');
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error(payload && payload.error ? payload.error : 'Xtream request failed');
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
          if (result.length === 0) setMessage('No live channels in this category.');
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
    if (!props.isActive) return;
    var timer = window.setInterval(function () { setNowMs(Date.now()); }, 60 * 1000);
    return function () { window.clearInterval(timer); };
  }, [props.isActive]);

  useEffect(function () {
    if (props.isActive) setMuted(true);
  }, [props.isActive, selectedStreamId]);

  useEffect(
    function () {
      var video = videoRef.current;
      if (!props.isActive || !selectedChannel || !video) return;
      var activeVideo = video;
      var activeChannel = selectedChannel;
      var cancelled = false;
      var hls: Hls | null = null;
      var mpegtsPlayer: { on: (event: string, listener: (...args: any[]) => void) => void; attachMediaElement: (mediaElement: HTMLMediaElement) => void; load: () => void; play: () => Promise<void> | void; pause: () => void; unload: () => void; detachMediaElement: () => void; destroy: () => void } | null = null;
      function reportPlaybackError(statusCode?: number, detail?: string) {
        if (statusCode === 504 || (detail && detail.indexOf('504') >= 0)) {
          setVideoStatus('Provider timeout (504). Check concurrent-stream limits or the provider stream server.');
        } else if (statusCode) {
          setVideoStatus('Stream unavailable (HTTP ' + statusCode + ')');
        } else {
          setVideoStatus('Stream unavailable' + (detail ? ': ' + detail : ''));
        }
      }
      function markLive() {
        if (!cancelled) setVideoStatus('Live');
      }
      activeVideo.addEventListener('playing', markLive);
      activeVideo.muted = muted;
      activeVideo.playsInline = true;
      activeVideo.controls = true;
      setVideoStatus('Loading ' + activeChannel.name);

      if (activeChannel.streamFormat === 'ts') {
        import('mpegts.js').then(function (module) {
          if (cancelled) return;
          var MpegtsRuntime = module.default;
          if (!MpegtsRuntime.isSupported()) {
            setVideoStatus('MPEG-TS playback is not supported in this browser.');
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
              if (!cancelled) setVideoStatus('Tap play to start');
            });
          }
        }).catch(function () {
          if (!cancelled) setVideoStatus('MPEG-TS player could not be loaded.');
        });
        return function () {
          cancelled = true;
          activeVideo.removeEventListener('playing', markLive);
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
            setVideoStatus('Live');
            activeVideo.play().catch(function () { setVideoStatus('Tap play to start'); });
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
            if (!cancelled) setVideoStatus('Live');
          }).catch(function () {
            if (!cancelled) setVideoStatus('Tap play to start');
          });
        } else {
          setVideoStatus('HLS playback is not supported in this browser.');
        }
      }).catch(function () {
        if (!cancelled) setVideoStatus('HLS player could not be loaded.');
      });

      return function () {
        cancelled = true;
        activeVideo.removeEventListener('playing', markLive);
        if (hls) hls.destroy();
        activeVideo.pause();
        activeVideo.removeAttribute('src');
        activeVideo.load();
      };
    },
    [props.isActive, selectedChannel ? selectedChannel.streamUrl : '', selectedChannel ? selectedChannel.streamFormat : '']
  );

  useEffect(function () {
    var video = videoRef.current;
    if (video) video.muted = muted;
  }, [muted]);

  var filteredChannels = channels.filter(function (channel) {
    return channel.name.toLowerCase().indexOf(search.trim().toLowerCase()) >= 0;
  });
  var programs = selectedStreamId && epgCache[selectedStreamId] ? epgCache[selectedStreamId].programs : [];
  var currentProgram = findCurrentProgram(programs, nowMs) || null;
  var nextPrograms = programs.filter(function (program) {
    return programTimestamp(program, true) > nowMs;
  }).slice(0, 4);

  function handleCategoryChange(event: Event) {
    setCategoryId((event.currentTarget as HTMLSelectElement).value);
  }

  function handleSearch(event: Event) {
    setSearch((event.currentTarget as HTMLInputElement).value);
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
          <h1>Live TV &amp; EPG</h1>
          <p>{channels.length > 0 ? String(channels.length) + ' channels' : 'Xtream Codes live channels and programme guide'}</p>
        </div>
        {configured ? (
          <div class="xtream-header-controls">
            {sources.filter(function (source) { return source.enabled && source.configured; }).length > 1 ? (
              <label class="xtream-category-control">
                <span>Provider</span>
                <select value={selectedSource} onChange={function (event) {
                  setSelectedSource((event.currentTarget as HTMLSelectElement).value);
                  setConfigured(null); setCategories([]); setCategoryId(''); setChannels([]); setSelectedStreamId(''); setMessage('');
                }} aria-label="Xtream provider">
                  {sources.filter(function (source) { return source.enabled && source.configured; }).map(function (source) {
                    return <option value={source.id}>{source.name}</option>;
                  })}
                </select>
              </label>
            ) : null}
            <label class="xtream-category-control">
              <span>Category</span>
              <select value={categoryId} onChange={handleCategoryChange}>
                <option value="">Choose a category</option>
                {categories.map(function (category) {
                  return <option value={category.categoryId}>{category.categoryName}</option>;
                })}
              </select>
            </label>
            <input class="xtream-search" type="search" value={search} onInput={handleSearch} placeholder="Search channels" aria-label="Search live channels" />
          </div>
        ) : null}
      </header>

      {configured === null ? (
        <div class="xtream-notice" role="status">Checking Xtream configuration…</div>
      ) : configured === false ? (
        <div class="xtream-notice" role="status">
          <h2>Configure your Xtream account</h2>
          <p>{message}</p>
          <p>Credentials stay on the Go API server and are not sent back to this page.</p>
        </div>
      ) : message && channels.length === 0 && !loading ? (
        <div class="xtream-notice" role="alert">{message}</div>
      ) : (
        <div class="xtream-layout">
          <section class="xtream-channel-panel" aria-label="Live channels">
            <div class="xtream-channel-list-header">
              <strong>Channels</strong>
              <span>{filteredChannels.length}{epgLoading ? ' · EPG ' + epgProgress.done + '/' + epgProgress.total : ''}</span>
            </div>
            <div class="xtream-channel-list">
              {filteredChannels.map(function (channel) {
                var active = channel.streamId === selectedStreamId;
                return (
                  <button
                    type="button"
                    class={active ? 'xtream-channel xtream-channel-active' : 'xtream-channel'}
                    onClick={function () { setSelectedStreamId(channel.streamId); }}
                    aria-current={active ? 'true' : undefined}
                  >
                    {channel.icon ? <img src={channel.icon} alt="" loading="lazy" /> : <span class="xtream-channel-placeholder">TV</span>}
                    <span class="xtream-channel-copy">
                      <span class="xtream-channel-name">{channel.name}</span>
                      <span class="xtream-channel-program">
                        {findCurrentProgram(epgCache[channel.streamId]?.programs || [], nowMs)?.title || (epgCache[channel.streamId] ? 'No current programme data' : epgLoading ? 'Loading programme guide…' : 'Programme guide not loaded')}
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

          <section class="xtream-main-panel" aria-label="Live player and programme guide">
            <div class="xtream-player-card">
              {selectedChannel ? (
                <>
                  <div class="xtream-player-heading">
                    <h2>{selectedChannel.name}</h2>
                    <span class="xtream-live-badge">LIVE</span>
                  </div>
                  <div class="xtream-video-wrap">
                    <video ref={videoRef} class="xtream-video" muted={muted} playsInline controls preload="none" />
                    {!selectedChannel ? <div class="xtream-video-placeholder">Select a channel</div> : null}
                  </div>
                  <div class="xtream-player-footer">
                    <span>{videoStatus}</span>
                    <button type="button" class="xtream-action" onClick={toggleMuted}>{muted ? 'Enable sound' : 'Mute'}</button>
                  </div>
                </>
              ) : <div class="xtream-empty">Select a channel to watch live.</div>}
            </div>

            <section class="xtream-epg-card" aria-label="Electronic programme guide">
              <div class="xtream-epg-heading">
                <div>
                  <div class="xtream-eyebrow">PROGRAMME GUIDE</div>
                  <h2>{selectedChannel ? selectedChannel.name : 'EPG'}</h2>
                </div>
                <div class="xtream-epg-tools">
                  <span>{epgLoading ? 'Loading ' + epgProgress.done + '/' + epgProgress.total : 'Now & next'}</span>
                  {categoryId && channels.length > 0 ? (
                    <button type="button" class="xtream-epg-refresh" onClick={refreshCategoryEpg} disabled={epgLoading} aria-label="Refresh EPG for this category" title="Refresh EPG for this category">
                      {epgLoading ? '…' : '↻'}
                    </button>
                  ) : null}
                </div>
              </div>
              {currentProgram ? (
                <article class="xtream-program xtream-program-current">
                  <div class="xtream-program-time">{formatProgramTime(programTimestamp(currentProgram, true))}–{formatProgramTime(programTimestamp(currentProgram, false))} · NOW</div>
                  <h3>{currentProgram.title || 'Current programme'}</h3>
                  {currentProgram.description ? <p>{currentProgram.description}</p> : null}
                </article>
              ) : null}
              {nextPrograms.map(function (program) {
                return (
                  <article class="xtream-program">
                    <div class="xtream-program-time">{formatProgramTime(programTimestamp(program, true))}–{formatProgramTime(programTimestamp(program, false))}</div>
                    <h3>{program.title || 'Programme'}</h3>
                    {program.description ? <p>{program.description}</p> : null}
                  </article>
                );
              })}
              {!epgLoading && !currentProgram && nextPrograms.length === 0 ? <div class="xtream-empty">No programme data for this channel.</div> : null}
            </section>
          </section>
        </div>
      )}
    </main>
  );
}
