import { useEffect, useRef, useState } from 'preact/hooks';

interface Point { lat: number; lon: number; }
interface LocationChoice extends Point { name?: string; region?: string; timezone?: string; }
interface GeocodingResult {
  name: string;
  latitude: number;
  longitude: number;
  admin1?: string;
  admin2?: string;
  country?: string;
  timezone?: string;
}
interface LocationMapPickerProps {
  initial: Point;
  onCancel: () => void;
  onConfirm: (point: LocationChoice) => void;
}

const TILE_SIZE = 256;
const MAP_HEIGHT = 380;
const MAX_LAT = 85.05112878;

function project(point: Point, zoom: number): Point {
  const scale = TILE_SIZE * Math.pow(2, zoom);
  const lat = Math.max(-MAX_LAT, Math.min(MAX_LAT, point.lat)) * Math.PI / 180;
  return {
    lon: ((point.lon + 180) / 360) * scale,
    lat: ((1 - Math.log(Math.tan(lat) + 1 / Math.cos(lat)) / Math.PI) / 2) * scale,
  };
}

function unproject(point: Point, zoom: number): Point {
  const scale = TILE_SIZE * Math.pow(2, zoom);
  const lon = point.lon / scale * 360 - 180;
  const n = Math.PI - (2 * Math.PI * point.lat) / scale;
  const lat = (180 / Math.PI) * Math.atan(Math.sinh(n));
  return { lat: Math.max(-90, Math.min(90, lat)), lon: Math.max(-180, Math.min(180, lon)) };
}

function clampZoom(zoom: number): number {
  return Math.max(2, Math.min(18, zoom));
}

export function LocationMapPicker(props: LocationMapPickerProps) {
  const initial = {
    lat: Number.isFinite(props.initial.lat) ? props.initial.lat : 0,
    lon: Number.isFinite(props.initial.lon) ? props.initial.lon : 0,
  };
  const [center, setCenter] = useState<Point>(initial);
  const [selected, setSelected] = useState<Point>(initial);
  const [zoom, setZoom] = useState(5);
  const [width, setWidth] = useState(640);
  const [tilesUnavailable, setTilesUnavailable] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [searchResults, setSearchResults] = useState<GeocodingResult[]>([]);
  const [searching, setSearching] = useState(false);
  const [searchError, setSearchError] = useState('');
  const [selectedPlace, setSelectedPlace] = useState<LocationChoice | null>(null);
  const [locating, setLocating] = useState(false);
  const [locationError, setLocationError] = useState('');
  const mapRef = useRef<HTMLDivElement>(null);
  const gestureRef = useRef<any>(null);
  const searchAbortRef = useRef<AbortController | null>(null);
  const searchRequestRef = useRef(0);

  useEffect(function () {
    const node = mapRef.current;
    if (!node) return;
    const measure = function () { setWidth(Math.max(280, node.clientWidth)); };
    measure();
    if (typeof ResizeObserver !== 'undefined') {
      const observer = new ResizeObserver(measure);
      observer.observe(node);
      return function () { observer.disconnect(); };
    }
    window.addEventListener('resize', measure);
    return function () { window.removeEventListener('resize', measure); };
  }, []);

  useEffect(function () {
    return function () {
      if (searchAbortRef.current) searchAbortRef.current.abort();
    };
  }, []);

  function useCurrentLocation() {
    if (typeof navigator === 'undefined' || !navigator.geolocation) {
      setLocationError('Your browser does not provide location access.');
      return;
    }
    setLocating(true);
    setLocationError('');
    navigator.geolocation.getCurrentPosition(function (position) {
      const point = { lat: position.coords.latitude, lon: position.coords.longitude };
      let timezone = '';
      try {
        timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || '';
      } catch (_err) {
        // Coordinates can still be used when timezone detection is unavailable.
      }
      setSelected(point);
      setCenter(point);
      setZoom(12);
      setSelectedPlace({ ...point, name: 'Current location', timezone: timezone });
      setLocating(false);
    }, function (error) {
      setLocationError(error && error.code === error.PERMISSION_DENIED
        ? 'Location access was denied. Search or choose a point on the map.'
        : 'Unable to determine your current location.');
      setLocating(false);
    }, { enableHighAccuracy: false, timeout: 10000, maximumAge: 300000 });
  }

  useEffect(function () {
    if (initial.lat === 0 && initial.lon === 0) useCurrentLocation();
  }, []);

  async function searchLocations() {
    const query = searchQuery.trim();
    if (query.length < 2) {
      setSearchError('Enter at least two characters to search.');
      setSearchResults([]);
      return;
    }
    if (searchAbortRef.current) searchAbortRef.current.abort();
    const controller = new AbortController();
    searchAbortRef.current = controller;
    const requestId = ++searchRequestRef.current;
    setSearching(true);
    setSearchError('');
    try {
      const params = new URLSearchParams({ name: query, count: '8', language: 'en', format: 'json' });
      const response = await fetch('https://geocoding-api.open-meteo.com/v1/search?' + params.toString(), {
        headers: { Accept: 'application/json' },
        cache: 'no-store',
        referrerPolicy: 'strict-origin-when-cross-origin',
        signal: controller.signal,
      });
      if (!response.ok) throw new Error('Location search is temporarily unavailable.');
      const payload = await response.json();
      const results = Array.isArray(payload.results) ? payload.results.filter(function (result: any) {
        return result && typeof result.name === 'string' && Number.isFinite(Number(result.latitude)) && Number.isFinite(Number(result.longitude));
      }).slice(0, 8) : [];
      if (requestId !== searchRequestRef.current) return;
      setSearchResults(results);
      if (results.length === 0) setSearchError('No matching places found. Try a nearby city or a more specific name.');
    } catch (error) {
      if (requestId === searchRequestRef.current && !(error instanceof DOMException && error.name === 'AbortError')) {
        setSearchError(error instanceof Error ? error.message : 'Location search failed.');
        setSearchResults([]);
      }
    } finally {
      if (requestId === searchRequestRef.current) setSearching(false);
    }
  }

  function selectSearchResult(result: GeocodingResult) {
    const point = { lat: Number(result.latitude), lon: Number(result.longitude) };
    const region = [result.admin1, result.country].filter(Boolean).join(', ');
    const choice: LocationChoice = { ...point, name: result.name, region: region || result.admin2 || '', timezone: result.timezone || '' };
    setSelected(point);
    setCenter(point);
    setZoom(12);
    setSelectedPlace(choice);
    setSearchQuery([result.name, result.admin1, result.country].filter(Boolean).join(', '));
    setSearchResults([]);
    setSearchError('');
  }

  const tiles = [] as Array<{ key: string; url: string; left: number; top: number }>;
  const scale = Math.pow(2, zoom);
  const centerPixel = project(center, zoom);
  const originX = centerPixel.lon - width / 2;
  const originY = centerPixel.lat - MAP_HEIGHT / 2;
  const minTileX = Math.floor(originX / TILE_SIZE);
  const maxTileX = Math.floor((originX + width) / TILE_SIZE);
  const minTileY = Math.max(0, Math.floor(originY / TILE_SIZE));
  const maxTileY = Math.min(scale - 1, Math.floor((originY + MAP_HEIGHT) / TILE_SIZE));
  for (let tileY = minTileY; tileY <= maxTileY; tileY++) {
    for (let tileX = minTileX; tileX <= maxTileX; tileX++) {
      const wrappedX = ((tileX % scale) + scale) % scale;
      tiles.push({
        key: zoom + '-' + tileX + '-' + tileY,
        url: 'https://tile.openstreetmap.org/' + zoom + '/' + wrappedX + '/' + tileY + '.png',
        left: tileX * TILE_SIZE - originX,
        top: tileY * TILE_SIZE - originY,
      });
    }
  }

  const selectedPixel = project(selected, zoom);
  const markerX = selectedPixel.lon - originX;
  const markerY = selectedPixel.lat - originY;

  function pointerDown(event: any) {
    if (event.button !== undefined && event.button !== 0) return;
    const pixel = project(center, zoom);
    gestureRef.current = {
      startX: event.clientX,
      startY: event.clientY,
      worldX: pixel.lon,
      worldY: pixel.lat,
      moved: false,
    };
    if (event.currentTarget.setPointerCapture) event.currentTarget.setPointerCapture(event.pointerId);
  }

  function pointerMove(event: any) {
    const gesture = gestureRef.current;
    if (!gesture) return;
    const dx = event.clientX - gesture.startX;
    const dy = event.clientY - gesture.startY;
    if (Math.abs(dx) + Math.abs(dy) > 4) gesture.moved = true;
    if (gesture.moved) setCenter(unproject({ lon: gesture.worldX - dx, lat: gesture.worldY - dy }, zoom));
  }

  function pointerUp(event: any) {
    const gesture = gestureRef.current;
    if (!gesture) return;
    if (!gesture.moved) {
      const bounds = event.currentTarget.getBoundingClientRect();
      const point = unproject({
        lon: gesture.worldX + event.clientX - bounds.left - width / 2,
        lat: gesture.worldY + event.clientY - bounds.top - MAP_HEIGHT / 2,
      }, zoom);
      setSelected(point);
      setSelectedPlace(null);
      setCenter(point);
    }
    gestureRef.current = null;
  }

  function keyboardMove(event: any) {
    const delta = 80;
    let dx = 0;
    let dy = 0;
    if (event.key === 'ArrowLeft') dx = -delta;
    else if (event.key === 'ArrowRight') dx = delta;
    else if (event.key === 'ArrowUp') dy = -delta;
    else if (event.key === 'ArrowDown') dy = delta;
    else if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      setSelected(center);
      setSelectedPlace(null);
      return;
    } else return;
    event.preventDefault();
    const pixel = project(center, zoom);
    setCenter(unproject({ lon: pixel.lon + dx, lat: pixel.lat + dy }, zoom));
  }

  return (
    <div class="settings-map-backdrop" role="presentation">
      <section class="settings-map-dialog" role="dialog" aria-modal="true" aria-labelledby="settings-map-title">
        <header class="settings-map-header">
          <div><h2 id="settings-map-title">Choose a location</h2><p>Search for a place, or drag the map and click to place the pin.</p></div>
          <button type="button" class="settings-close" onClick={props.onCancel} aria-label="Close map">×</button>
        </header>
        <div class="settings-map-search" role="search">
          <input
            type="search"
            value={searchQuery}
            placeholder="Search a city or place"
            aria-label="Search weather location"
            onInput={function (event) { setSearchQuery((event.currentTarget as HTMLInputElement).value); }}
            onKeyDown={function (event) {
              if (event.key === 'Enter') { event.preventDefault(); void searchLocations(); }
            }}
          />
          <button type="button" class="settings-save" disabled={searching} onClick={function () { void searchLocations(); }}>{searching ? 'Searching…' : 'Search'}</button>
          <button type="button" class="settings-map-location" disabled={locating} onClick={useCurrentLocation}>{locating ? 'Locating…' : 'Use my location'}</button>
          {locationError ? <span class="settings-map-search-error" role="status">{locationError}</span> : null}
          {searchError ? <span class="settings-map-search-error" role="status">{searchError}</span> : null}
          {searchResults.length > 0 ? <div class="settings-map-search-results" role="listbox" aria-label="Matching places">
            {searchResults.map(function (result, index) {
              const detail = [result.admin1, result.country].filter(Boolean).join(', ');
              return <button type="button" role="option" key={result.name + '-' + result.latitude + '-' + index} onClick={function () { selectSearchResult(result); }}>
                <strong>{result.name}</strong><span>{detail || result.admin2 || 'Place'}</span>
              </button>;
            })}
          </div> : null}
        </div>
        <div
          ref={mapRef}
          class="settings-map-canvas"
          style={{ height: MAP_HEIGHT + 'px' }}
          role="application"
          aria-label="Interactive map. Drag or use arrow keys to move; click or press Enter to select."
          tabIndex={0}
          onPointerDown={pointerDown}
          onPointerMove={pointerMove}
          onPointerUp={pointerUp}
          onPointerCancel={function () { gestureRef.current = null; }}
          onKeyDown={keyboardMove}
        >
          <div class="settings-map-tiles" aria-hidden="true">
            {tiles.map(function (tile) {
              return <img
                key={tile.key}
                src={tile.url}
                alt=""
                draggable={false}
                referrerPolicy="strict-origin-when-cross-origin"
                onError={function () { setTilesUnavailable(true); }}
                style={{ left: tile.left + 'px', top: tile.top + 'px' }}
              />;
            })}
          </div>
          <div class="settings-map-shade" aria-hidden="true" />
          {markerX >= 0 && markerX <= width && markerY >= 0 && markerY <= MAP_HEIGHT
            ? <div class="settings-map-marker" style={{ left: markerX + 'px', top: markerY + 'px' }} aria-hidden="true"><span /></div>
            : null}
          <div class="settings-map-zoom" onPointerDown={function (event: any) { event.stopPropagation(); }}>
            <button type="button" onClick={function () { setZoom(function (value) { return clampZoom(value + 1); }); }} aria-label="Zoom in">+</button>
            <button type="button" onClick={function () { setZoom(function (value) { return clampZoom(value - 1); }); }} aria-label="Zoom out">−</button>
          </div>
          {tilesUnavailable ? <div class="settings-map-unavailable">Map tiles could not be loaded. You can still select a point.</div> : null}
        </div>
        <div class="settings-map-footer">
          <div class="settings-map-coordinates"><strong>{selectedPlace ? selectedPlace.name : 'Selected coordinates'}</strong><span>{selected.lat.toFixed(5)}, {selected.lon.toFixed(5)}{selectedPlace && selectedPlace.timezone ? ' · ' + selectedPlace.timezone : ''}</span></div>
          <div class="settings-map-actions">
            <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer" class="settings-map-attribution">© OpenStreetMap contributors</a>
            <button type="button" class="settings-cancel" onClick={props.onCancel}>Cancel</button>
            <button type="button" class="settings-save" onClick={function () { props.onConfirm(selectedPlace || selected); }}>Use location</button>
          </div>
        </div>
      </section>
    </div>
  );
}
