import { useEffect, useState } from 'preact/hooks';
import { LocationMapPicker } from './LocationMapPicker';
import { getLanguagePreference, saveLanguage } from '../utils/i18n';

interface CitySetting { id: string; name: string; region: string; lat: number; lon: number; timezone: string; }
interface StockSetting { symbol: string; label: string; name: string; format: 'currency' | 'points' | 'yield'; }
interface SourceSetting { id: string; name: string; enabled: boolean; configured: boolean; url: string; }
interface XtreamSetting { id: string; name: string; enabled: boolean; configured: boolean; baseUrl: string; streamBaseUrl: string; username: string; password: string; categoriesConfigured?: boolean; categoryIds?: string[]; }
interface SlideSettings { weather: boolean; stocks: boolean; calendar: boolean; world: boolean; news: boolean; photos: boolean; streams: boolean; xtream: boolean; }
interface SettingsForm {
  units: 'C' | 'F'; timeFormat: '12h' | '24h'; calendarCountries: string[]; sectionOrder: SectionKey[]; cities: CitySetting[];
  stocks: { defaultRange: string; symbols: StockSetting[] };
  slides: SlideSettings;
  feeds: SourceSetting[]; m3uSources: SourceSetting[]; xtreamSources: XtreamSetting[];
}
interface SettingsDashboardProps { onClose: () => void; onSaved: () => void; onUnauthorized: () => void; }
type SettingsPage = 'overview' | 'appearance' | 'weather' | 'stocks' | 'calendar' | 'world' | 'news' | 'photos' | 'streams' | 'xtream';
type SectionKey = keyof SlideSettings;

const SECTION_OPTIONS: Array<{ key: SectionKey; label: string; description: string }> = [
  { key: 'weather', label: 'Weather', description: 'Forecasts, local time, and city cards.' },
  { key: 'stocks', label: 'Stocks', description: 'Watchlist, markets, and stock charts.' },
  { key: 'calendar', label: 'Calendar', description: 'Calendar events and trip countdowns.' },
  { key: 'world', label: 'World', description: 'World map, local clocks, and currencies.' },
  { key: 'photos', label: 'Photos', description: 'Photo slideshow and seasonal themes.' },
  { key: 'streams', label: 'Live streams', description: 'Channels from your M3U playlists.' },
  { key: 'xtream', label: 'Xtream', description: 'Live TV and EPG from your providers.' },
  { key: 'news', label: 'News', description: 'Headlines from your RSS sources.' },
];
const CALENDAR_COUNTRIES = [
  { code: 'PT', name: 'Portugal' }, { code: 'US', name: 'United States' }, { code: 'GB', name: 'United Kingdom' },
  { code: 'ES', name: 'Spain' }, { code: 'FR', name: 'France' }, { code: 'DE', name: 'Germany' },
  { code: 'IT', name: 'Italy' }, { code: 'NL', name: 'Netherlands' }, { code: 'IE', name: 'Ireland' },
  { code: 'CA', name: 'Canada' }, { code: 'AU', name: 'Australia' }, { code: 'BR', name: 'Brazil' },
  { code: 'JP', name: 'Japan' }, { code: 'IN', name: 'India' }, { code: 'CN', name: 'China' }, { code: 'MX', name: 'Mexico' },
  { code: 'NZ', name: 'New Zealand' }, { code: 'ZA', name: 'South Africa' }, { code: 'CH', name: 'Switzerland' },
  { code: 'BE', name: 'Belgium' }, { code: 'AT', name: 'Austria' }, { code: 'DK', name: 'Denmark' },
  { code: 'SE', name: 'Sweden' }, { code: 'NO', name: 'Norway' }, { code: 'FI', name: 'Finland' },
  { code: 'PL', name: 'Poland' }, { code: 'GR', name: 'Greece' }, { code: 'TR', name: 'Türkiye' },
  { code: 'UA', name: 'Ukraine' },
];
const SETTINGS_PAGES: Array<{ id: SettingsPage; label: string; section?: SectionKey }> = [
  { id: 'overview', label: 'Overview' },
  { id: 'appearance', label: 'Preferences' },
  { id: 'weather', label: 'Weather', section: 'weather' },
  { id: 'stocks', label: 'Stocks', section: 'stocks' },
  { id: 'calendar', label: 'Calendar', section: 'calendar' },
  { id: 'world', label: 'World', section: 'world' },
  { id: 'news', label: 'News', section: 'news' },
  { id: 'photos', label: 'Photos', section: 'photos' },
  { id: 'streams', label: 'Live streams', section: 'streams' },
  { id: 'xtream', label: 'Xtream', section: 'xtream' },
];

function makeId(prefix: string): string {
  return prefix + '-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 8);
}

function normalizeSectionOrder(raw: unknown): SectionKey[] {
  var order: SectionKey[] = [];
  if (Array.isArray(raw)) {
    raw.forEach(function (value) {
      if (SECTION_OPTIONS.some(function (section) { return section.key === value; }) && order.indexOf(value as SectionKey) < 0) {
        order.push(value as SectionKey);
      }
    });
  }
  SECTION_OPTIONS.forEach(function (section) {
    if (order.indexOf(section.key) < 0) order.push(section.key);
  });
  return order;
}

function blankSettings(): SettingsForm {
  return {
    units: 'C', timeFormat: '24h', calendarCountries: ['PT'], sectionOrder: SECTION_OPTIONS.map(function (section) { return section.key; }), cities: [], stocks: { defaultRange: '1d', symbols: [] },
    slides: { weather: true, stocks: true, calendar: true, world: true, news: true, photos: false, streams: true, xtream: false },
    feeds: [], m3uSources: [], xtreamSources: [],
  };
}

export function SettingsDashboard(props: SettingsDashboardProps) {
  var _formState = useState<SettingsForm>(blankSettings());
  var form = _formState[0];
  var setForm = _formState[1];
  var _loadingState = useState(true);
  var loading = _loadingState[0];
  var setLoading = _loadingState[1];
  var _savingState = useState(false);
  var saving = _savingState[0];
  var setSaving = _savingState[1];
  var _messageState = useState('');
  var message = _messageState[0];
  var setMessage = _messageState[1];
  var _errorState = useState('');
  var error = _errorState[0];
  var setError = _errorState[1];
  var _pageState = useState<SettingsPage>('overview');
  var activePage = _pageState[0];
  var setActivePage = _pageState[1];
  var _mapCityState = useState<number | null>(null);
  var mapCityIndex = _mapCityState[0];
  var setMapCityIndex = _mapCityState[1];

  function applyView(view: any) {
    var savedSlides = view.slides || {};
    setForm({
      units: view.units === 'F' ? 'F' : 'C',
      timeFormat: view.timeFormat === '12h' ? '12h' : '24h',
      calendarCountries: Array.isArray(view.calendarCountries) && view.calendarCountries.length > 0
        ? view.calendarCountries
        : typeof view.calendarCountry === 'string' ? [view.calendarCountry] : ['PT'],
      sectionOrder: normalizeSectionOrder(view.sectionOrder),
      cities: Array.isArray(view.cities) ? view.cities : [],
      stocks: view.stocks || { defaultRange: '1d', symbols: [] },
      slides: {
        weather: savedSlides.weather !== false, stocks: savedSlides.stocks !== false,
        calendar: savedSlides.calendar !== false, world: savedSlides.world !== false,
        news: savedSlides.news !== false, photos: savedSlides.photos === true,
        streams: savedSlides.streams !== false, xtream: savedSlides.xtream === true,
      },
      feeds: (view.feeds || []).map(function (source: any) { return { ...source, url: '' }; }),
      m3uSources: (view.m3uSources || []).map(function (source: any) { return { ...source, url: '' }; }),
      xtreamSources: (view.xtreamSources || []).map(function (source: any) { return { ...source, baseUrl: '', streamBaseUrl: '', username: '', password: '', categoriesConfigured: source.categoriesConfigured === true, categoryIds: Array.isArray(source.categoryIds) ? source.categoryIds : [] }; }),
    });
  }

  useEffect(function () {
    var cancelled = false;
    fetch('/api/settings', { credentials: 'same-origin', cache: 'no-store' })
      .then(function (response) {
        return response.json().catch(function () { return {}; }).then(function (payload) {
          if (!response.ok) throw new Error(payload && payload.error ? payload.error : 'Unable to load settings');
          return payload;
        });
      })
      .then(function (payload) { if (!cancelled) applyView(payload); })
      .catch(function (err) {
        if (cancelled) return;
        if (err && String(err.message).indexOf('Google sign-in') >= 0) props.onUnauthorized();
        setError(err instanceof Error ? err.message : 'Unable to load settings.');
      })
      .then(function () { if (!cancelled) setLoading(false); });
    return function () { cancelled = true; };
  }, []);

  function updateSource(key: 'feeds' | 'm3uSources' | 'xtreamSources', id: string, field: string, value: string | boolean) {
    if (key === 'feeds' && id.indexOf('default-') === 0 && field !== 'enabled') return;
    setForm(function (previous) {
      var next = Object.assign({}, previous);
      (next[key] as any[]) = (previous[key] as any[]).map(function (source: any) {
        return source.id === id ? Object.assign({}, source, { [field]: value }) : source;
      });
      return next;
    });
  }

  function addSource(kind: 'feeds' | 'm3uSources' | 'xtreamSources') {
    setForm(function (previous) {
      var next = Object.assign({}, previous);
      if (kind === 'xtreamSources') {
        next.xtreamSources = previous.xtreamSources.concat([{ id: makeId('xtream'), name: '', enabled: true, configured: false, baseUrl: '', streamBaseUrl: '', username: '', password: '', categoriesConfigured: false, categoryIds: [] }]);
      } else {
        var entry: SourceSetting = { id: makeId(kind), name: '', enabled: true, configured: false, url: '' };
        next[kind] = previous[kind].concat([entry]);
      }
      return next;
    });
  }

  function removeSource(kind: 'feeds' | 'm3uSources' | 'xtreamSources', id: string) {
    if (kind === 'feeds' && id.indexOf('default-') === 0) return;
    setForm(function (previous) {
      var next = Object.assign({}, previous);
      next[kind] = (previous[kind] as any[]).filter(function (source: any) { return source.id !== id; }) as any;
      return next;
    });
  }

  function updateCity(index: number, field: 'name' | 'region' | 'timezone', value: string) {
    setForm(function (previous) {
      var cities = previous.cities.slice();
      cities[index] = Object.assign({}, cities[index], { [field]: value });
      return Object.assign({}, previous, { cities: cities });
    });
  }

  function updateCityLocation(index: number, point: { lat: number; lon: number; name?: string; region?: string; timezone?: string }) {
    setForm(function (previous) {
      var cities = previous.cities.slice();
      var location = { lat: point.lat, lon: point.lon } as Record<string, unknown>;
      if (point.name) location.name = point.name;
      if (point.region) location.region = point.region;
      if (point.timezone) location.timezone = point.timezone;
      cities[index] = Object.assign({}, cities[index], location);
      return Object.assign({}, previous, { cities: cities });
    });
    setMapCityIndex(null);
  }

  function updateStock(index: number, field: keyof StockSetting, value: string) {
    setForm(function (previous) {
      var symbols = previous.stocks.symbols.slice();
      symbols[index] = Object.assign({}, symbols[index], { [field]: value });
      return Object.assign({}, previous, { stocks: Object.assign({}, previous.stocks, { symbols: symbols }) });
    });
  }

  function addCity() {
    var id = makeId('city');
    setForm(function (previous) {
      var fallback = previous.cities[0];
      var initialCity = fallback
        ? { id: id, name: fallback.name, region: fallback.region, lat: fallback.lat, lon: fallback.lon, timezone: fallback.timezone }
        : { id: id, name: 'Current location', region: '', lat: 0, lon: 0, timezone: '' };
      return Object.assign({}, previous, { cities: previous.cities.concat([initialCity]) });
    });

    if (typeof navigator !== 'undefined' && navigator.geolocation) {
      navigator.geolocation.getCurrentPosition(function (position) {
        var lat = position.coords.latitude;
        var lon = position.coords.longitude;
        var timezone = '';
        try {
          timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || '';
        } catch (_err) {
          // The coordinates are still useful if timezone detection is unavailable.
        }
        setForm(function (previous) {
          var cities = previous.cities.map(function (city) {
            if (city.id !== id) return city;
            return Object.assign({}, city, { name: 'Current location', region: '', lat: lat, lon: lon, timezone: timezone });
          });
          return Object.assign({}, previous, { cities: cities });
        });
        setError('');
      }, function () {
        // Keep the configured-city fallback already applied by setForm.
        setError('Location detection unavailable. Add or select one of your configured locations below.');
      }, { enableHighAccuracy: false, timeout: 10000, maximumAge: 300000 });
    } else {
      setError('Location detection unavailable. Add or select one of your configured locations below.');
    }
  }

  function useMyLocationAsDefault() {
    if (typeof navigator === 'undefined' || !navigator.geolocation) {
      setError('Location detection unavailable. Choose a location from your configured list below.');
      return;
    }
    setError('');
    navigator.geolocation.getCurrentPosition(function (position) {
      var lat = position.coords.latitude;
      var lon = position.coords.longitude;
      var timezone = '';
      try {
        timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || '';
      } catch (_err) {
        // Coordinates are sufficient if timezone detection is unavailable.
      }
      setForm(function (previous) {
        if (previous.cities.length === 0) {
          return Object.assign({}, previous, { cities: [{ id: makeId('city'), name: 'Current location', region: '', lat: lat, lon: lon, timezone: timezone }] });
        }
        var cities = previous.cities.slice();
        cities[0] = Object.assign({}, cities[0], { name: 'Current location', region: '', lat: lat, lon: lon, timezone: timezone });
        return Object.assign({}, previous, { cities: cities });
      });
      setError('');
    }, function () {
      setError('Location detection unavailable. Using your configured location list instead.');
    }, { enableHighAccuracy: false, timeout: 10000, maximumAge: 300000 });
  }

  function removeCity(index: number) {
    if (form.cities.length <= 1) {
      setError('At least one weather location must remain.');
      return;
    }
    setForm(function (previous) { return Object.assign({}, previous, { cities: previous.cities.filter(function (_city, i) { return i !== index; }) }); });
    if (mapCityIndex === index) setMapCityIndex(null);
  }

  function addStock() {
    setForm(function (previous) {
      return Object.assign({}, previous, { stocks: Object.assign({}, previous.stocks, { symbols: previous.stocks.symbols.concat([{ symbol: '', label: '', name: '', format: 'currency' as const }]) }) });
    });
  }

  function removeStock(index: number) {
    setForm(function (previous) { return Object.assign({}, previous, { stocks: Object.assign({}, previous.stocks, { symbols: previous.stocks.symbols.filter(function (_stock, i) { return i !== index; }) }) }); });
  }

  function moveStock(index: number, direction: -1 | 1) {
    var target = index + direction;
    if (target < 0 || target >= form.stocks.symbols.length) return;
    setForm(function (previous) {
      var symbols = previous.stocks.symbols.slice();
      var moving = symbols[index];
      symbols[index] = symbols[target];
      symbols[target] = moving;
      return Object.assign({}, previous, { stocks: Object.assign({}, previous.stocks, { symbols: symbols }) });
    });
  }

  function setSectionEnabled(key: SectionKey, enabled: boolean) {
    if (!enabled) {
      var enabledCount = SECTION_OPTIONS.filter(function (section) { return form.slides[section.key]; }).length;
      if (enabledCount <= 1) {
        setError('At least one dashboard section must remain enabled.');
        return;
      }
    }
    setError('');
    setForm(function (previous) { return Object.assign({}, previous, { slides: Object.assign({}, previous.slides, { [key]: enabled }) }); });
  }

  function moveSection(key: SectionKey, direction: -1 | 1) {
    var currentIndex = form.sectionOrder.indexOf(key);
    var nextIndex = currentIndex + direction;
    if (currentIndex < 0 || nextIndex < 0 || nextIndex >= form.sectionOrder.length) return;
    var order = form.sectionOrder.slice();
    order.splice(currentIndex, 1);
    order.splice(nextIndex, 0, key);
    setError('');
    setForm(Object.assign({}, form, { sectionOrder: order }));
  }

  function setPage(page: SettingsPage) {
    setError('');
    setActivePage(page);
  }

  function saveSettings(event: Event) {
    event.preventDefault();
    if (saving) return;
    setSaving(true); setError(''); setMessage('');
    fetch('/api/settings', {
      method: 'PUT', credentials: 'same-origin', cache: 'no-store',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(form),
    })
      .then(function (response) {
        return response.json().catch(function () { return {}; }).then(function (payload) {
          if (!response.ok) throw new Error(payload && payload.error ? payload.error : 'Unable to save settings');
          return payload;
        });
      })
      .then(function (payload) { applyView(payload); setMessage('Settings saved. Applying your changes…'); props.onSaved(); })
      .catch(function (err) {
        if (err && String(err.message).indexOf('Google sign-in') >= 0) props.onUnauthorized();
        setError(err instanceof Error ? err.message : 'Unable to save settings.');
      })
      .then(function () { setSaving(false); });
  }

  function sectionToggle(key: SectionKey) {
    const section = SECTION_OPTIONS.filter(function (item) { return item.key === key; })[0];
    return <label class="settings-toggle" key={key}>
      <input type="checkbox" checked={form.slides[key]} onChange={function (event) { setSectionEnabled(key, (event.currentTarget as HTMLInputElement).checked); }} />
      <span class="settings-toggle-copy"><strong>{section.label}</strong><small>{section.description}</small></span>
      <span class={'settings-toggle-state' + (form.slides[key] ? ' is-on' : '')}>{form.slides[key] ? 'On' : 'Off'}</span>
    </label>;
  }

  const selectedMapCity = mapCityIndex === null ? null : form.cities[mapCityIndex];

  return (
    <div class="settings-overlay" role="dialog" aria-modal="true" aria-label="Dashboard settings">
      <header class="settings-header">
        <div><div class="settings-kicker">GLANCE ACCOUNT</div><h1>Dashboard settings</h1><p>Changes are private to your Google account.</p></div>
        <div class="settings-header-actions">
          <a href="/api/auth?action=logout" class="settings-signout">Sign out</a>
          <button type="button" class="settings-close" onClick={props.onClose} aria-label="Close settings">×</button>
        </div>
      </header>
      {loading ? <div class="settings-message">Loading your settings…</div> : null}
      {error ? <div class="settings-error" role="alert">{error}</div> : null}
      {message ? <div class="settings-success" role="status">{message}</div> : null}
      {!loading ? (
        <form class="settings-form" onSubmit={saveSettings}>
          <nav class="settings-nav" role="tablist" aria-label="Settings pages" aria-orientation="vertical">
            {SETTINGS_PAGES.map(function (page) {
              const isSelected = activePage === page.id;
              return <button
                key={page.id}
                type="button"
                role="tab"
                id={'settings-tab-' + page.id}
                aria-selected={isSelected}
                aria-controls="settings-page-panel"
                class={'settings-nav-item' + (isSelected ? ' is-active' : '')}
                onClick={function () { setPage(page.id); }}
              >
                <span>{page.label}</span>
                {page.section ? <span class={'settings-nav-state' + (form.slides[page.section] ? ' is-on' : '')}>{form.slides[page.section] ? 'On' : 'Off'}</span> : null}
              </button>;
            })}
          </nav>
          <div class="settings-page-panel" id="settings-page-panel" role="tabpanel" aria-labelledby={'settings-tab-' + activePage}>
            {activePage === 'overview' ? <>
              <section class="settings-section">
                <div class="settings-section-heading"><div><h2>Dashboard sections</h2><p>Choose which pages appear in your dashboard rotation and navigation.</p></div></div>
                <div class="settings-section-order-list">{form.sectionOrder.map(function (key, index) {
                  var section = SECTION_OPTIONS.filter(function (item) { return item.key === key; })[0];
                  return <div class="settings-section-order-row" key={key}>
                    <span class="settings-order-number">{index + 1}</span>
                    {sectionToggle(key)}
                    <div class="settings-order-actions">
                      <button type="button" class="settings-order-button" disabled={index === 0} onClick={function () { moveSection(key, -1); }} aria-label={'Move ' + section.label + ' up'}>↑</button>
                      <button type="button" class="settings-order-button" disabled={index === form.sectionOrder.length - 1} onClick={function () { moveSection(key, 1); }} aria-label={'Move ' + section.label + ' down'}>↓</button>
                    </div>
                  </div>;
                })}</div>
                <p class="settings-hint">Keep at least one section enabled. Use the arrows to set its dashboard order. Changes take effect after saving.</p>
              </section>
            </> : null}

            {activePage === 'appearance' ? <>
              <section class="settings-section">
                <div class="settings-section-heading"><div><h2>Preferences</h2><p>Units and clock format for your account.</p></div></div>
                <div class="settings-inline-fields">
                  <label>Temperature<select value={form.units} onChange={function (event) { setForm(Object.assign({}, form, { units: (event.currentTarget as HTMLSelectElement).value as 'C' | 'F' })); }}><option value="C">Celsius</option><option value="F">Fahrenheit</option></select></label>
                  <label>Clock<select value={form.timeFormat} onChange={function (event) { setForm(Object.assign({}, form, { timeFormat: (event.currentTarget as HTMLSelectElement).value as '12h' | '24h' })); }}><option value="24h">24-hour</option><option value="12h">12-hour</option></select></label>
                  <label>Language<select value={getLanguagePreference()} onChange={function (event) { saveLanguage((event.currentTarget as HTMLSelectElement).value as 'auto' | 'pt-PT' | 'en-GB'); }}><option value="auto">Use browser language</option><option value="pt-PT">Português (Portugal)</option><option value="en-GB">English (UK)</option></select></label>
                </div>
              </section>
            </> : null}

            {activePage === 'weather' ? <section class="settings-section">
              <div class="settings-section-heading"><div><h2>Weather locations</h2><p>Use your current location as the default, or choose from all configured locations below. Search results fill the city, region, and time zone.</p></div><div class="settings-header-actions"><button type="button" class="settings-add" onClick={useMyLocationAsDefault}>Use my location</button><button type="button" class="settings-add" onClick={addCity}>Add location</button></div></div>
              {form.cities.map(function (city, index) {
                return <div class="settings-city-card" key={city.id}>
                  <div class="settings-city-fields">
                    <label>City name<input value={city.name} onInput={function (event) { updateCity(index, 'name', (event.currentTarget as HTMLInputElement).value); }} placeholder="City name" /></label>
                    <label>Region or country<input value={city.region} onInput={function (event) { updateCity(index, 'region', (event.currentTarget as HTMLInputElement).value); }} placeholder="Region or country" /></label>
                    <label>Timezone<input value={city.timezone} onInput={function (event) { updateCity(index, 'timezone', (event.currentTarget as HTMLInputElement).value); }} placeholder="Europe/Lisbon" /></label>
                  </div>
                  <div class="settings-city-location">
                    <div><strong>Map coordinates</strong><span>{Number(city.lat).toFixed(5)}, {Number(city.lon).toFixed(5)}</span></div>
                    <button type="button" class="settings-add" onClick={function () { setMapCityIndex(index); }}>Choose on map</button>
                    <button type="button" class="settings-remove" onClick={function () { removeCity(index); }} aria-label={'Remove ' + (city.name || 'location')}>Remove</button>
                  </div>
                </div>;
              })}
              {form.cities.length === 0 ? <div class="settings-empty">No locations configured. Add one to get started.</div> : null}
            </section> : null}

            {activePage === 'stocks' ? <section class="settings-section">
              <div class="settings-section-heading"><div><h2>Stocks</h2><p>Symbols shown in your watchlist and charts. Use the arrows to set their order.</p></div><button type="button" class="settings-add" onClick={addStock}>Add stock</button></div>
              {form.stocks.symbols.map(function (stock, index) {
                return <div class="settings-row settings-stock-row" key={index}>
                  <label>Symbol<input value={stock.symbol} onInput={function (event) { updateStock(index, 'symbol', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label>Label<input value={stock.label} onInput={function (event) { updateStock(index, 'label', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label>Name<input value={stock.name} onInput={function (event) { updateStock(index, 'name', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label>Format<select value={stock.format} onChange={function (event) { updateStock(index, 'format', (event.currentTarget as HTMLSelectElement).value as StockSetting['format']); }}><option value="currency">Currency</option><option value="points">Points</option><option value="yield">Yield</option></select></label>
                  <div class="settings-order-actions">
                    <button type="button" class="settings-order-button" disabled={index === 0} onClick={function () { moveStock(index, -1); }} aria-label={'Move ' + (stock.label || stock.symbol || 'stock') + ' up'}>↑</button>
                    <button type="button" class="settings-order-button" disabled={index === form.stocks.symbols.length - 1} onClick={function () { moveStock(index, 1); }} aria-label={'Move ' + (stock.label || stock.symbol || 'stock') + ' down'}>↓</button>
                  </div>
                  <button type="button" class="settings-remove" onClick={function () { removeStock(index); }}>Remove</button>
                </div>;
              })}
            </section> : null}

            {activePage === 'calendar' ? <section class="settings-section">
              <div class="settings-section-heading"><div><h2>Calendar</h2><p>Choose the public-holiday calendar shown in your dashboard.</p></div></div>
              {sectionToggle('calendar')}
              <div class="settings-inline-fields">
                <label>Public holidays (select one or more)<select class="settings-multiselect" multiple size={7} onChange={function (event) {
                  var select = event.currentTarget as HTMLSelectElement;
                  var countries: string[] = [];
                  for (var optionIndex = 0; optionIndex < select.options.length; optionIndex++) {
                    if (select.options[optionIndex].selected) countries.push(select.options[optionIndex].value);
                  }
                  setForm(Object.assign({}, form, { calendarCountries: countries }));
                }}>
                  {CALENDAR_COUNTRIES.map(function (country) { return <option key={country.code} value={country.code} selected={form.calendarCountries.indexOf(country.code) >= 0}>{country.name}</option>; })}
                </select></label>
              </div>
              <div class="settings-info-card">Selected countries appear as separate public-holiday calendars. Your configured private calendars remain unchanged.</div>
            </section> : null}

            {activePage === 'world' ? <section class="settings-section">
              <div class="settings-section-heading"><div><h2>World</h2><p>World map, city clocks, and currency information.</p></div></div>
              {sectionToggle('world')}
              <div class="settings-info-card">World locations use the cities configured on the Weather page. <button type="button" class="settings-text-button" onClick={function () { setPage('weather'); }}>Manage weather locations</button></div>
            </section> : null}

            {activePage === 'news' ? <section class="settings-section">
              <div class="settings-section-heading"><div><h2>RSS sources</h2><p>Default feeds can only be disabled. Feeds you add can be edited or removed. Saved URLs are encrypted.</p></div><button type="button" class="settings-add" onClick={function () { addSource('feeds'); }}>Add RSS</button></div>
              {sectionToggle('news')}
              {form.feeds.map(function (source) {
                var isDefault = source.id.indexOf('default-') === 0;
                return <div class={isDefault ? 'settings-row settings-source-row settings-default-source-row' : 'settings-row settings-source-row'} key={source.id}>
                  {isDefault ? <div class="settings-source-name">{source.name}<small>Default feed</small></div> : <>
                    <label>Name<input value={source.name} onInput={function (event) { updateSource('feeds', source.id, 'name', (event.currentTarget as HTMLInputElement).value); }} /></label>
                    <label class="settings-url-field">Feed URL<input type="url" value={source.url} placeholder={source.configured ? 'Saved securely — enter a new URL to replace' : 'https://example.com/feed.xml'} onInput={function (event) { updateSource('feeds', source.id, 'url', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  </>}
                  <label class="settings-enabled"><input type="checkbox" checked={source.enabled} onChange={function (event) { updateSource('feeds', source.id, 'enabled', (event.currentTarget as HTMLInputElement).checked); }} /> Enabled</label>
                  {!isDefault ? <button type="button" class="settings-remove" onClick={function () { removeSource('feeds', source.id); }}>Remove</button> : null}
                </div>;
              })}
            </section> : null}

            {activePage === 'photos' ? <section class="settings-section">
              <div class="settings-section-heading"><div><h2>Photos</h2><p>Control whether your photos and seasonal slideshow appear in the dashboard.</p></div></div>
              {sectionToggle('photos')}
              <div class="settings-info-card">Photo albums and seasonal themes continue to use your dashboard’s configured photo source.</div>
            </section> : null}

            {activePage === 'streams' ? <section class="settings-section">
              <div class="settings-section-heading"><div><h2>M3U sources</h2><p>Playlist URLs are encrypted at rest; saved URLs are never returned to the browser.</p></div><button type="button" class="settings-add" onClick={function () { addSource('m3uSources'); }}>Add playlist</button></div>
              {sectionToggle('streams')}
              {form.m3uSources.map(function (source) {
                return <div class="settings-row settings-source-row" key={source.id}>
                  <label>Name<input value={source.name} onInput={function (event) { updateSource('m3uSources', source.id, 'name', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label class="settings-url-field">Playlist URL<input type="url" value={source.url} placeholder={source.configured ? 'Saved securely — enter a new URL to replace' : 'https://example.com/playlist.m3u'} onInput={function (event) { updateSource('m3uSources', source.id, 'url', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label class="settings-enabled"><input type="checkbox" checked={source.enabled} onChange={function (event) { updateSource('m3uSources', source.id, 'enabled', (event.currentTarget as HTMLInputElement).checked); }} /> Enabled</label>
                  <button type="button" class="settings-remove" onClick={function () { removeSource('m3uSources', source.id); }}>Remove</button>
                </div>;
              })}
            </section> : null}

            {activePage === 'xtream' ? <section class="settings-section">
              <div class="settings-section-heading"><div><h2>Xtream providers</h2><p>Credentials are encrypted in MongoDB and are not returned by settings. Direct stream URLs, which may contain provider credentials, are sent to your browser for playback. If playback is blocked on an HTTPS site, enter the HTTPS stream base supplied by your provider. Choose visible categories from the Xtream dashboard.</p></div><button type="button" class="settings-add" onClick={function () { addSource('xtreamSources'); }}>Add provider</button></div>
              {sectionToggle('xtream')}
              {form.xtreamSources.length === 0 ? <div class="settings-empty">No Xtream providers configured.</div> : null}
              {form.xtreamSources.map(function (source) {
                return <div class="settings-row settings-xtream-row" key={source.id}>
                  <label>Name<input value={source.name} onInput={function (event) { updateSource('xtreamSources', source.id, 'name', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label>API base URL<input type="url" value={source.baseUrl} placeholder={source.configured ? 'Saved securely — leave blank to keep' : 'http://provider.example:8080'} onInput={function (event) { updateSource('xtreamSources', source.id, 'baseUrl', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label>HTTPS stream base<input type="url" value={source.streamBaseUrl} placeholder={source.configured ? 'Optional — leave blank to keep' : 'https://provider.example:8443'} onInput={function (event) { updateSource('xtreamSources', source.id, 'streamBaseUrl', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label>Username<input value={source.username} autoComplete="off" placeholder={source.configured ? 'Saved securely — leave blank to keep' : 'Username'} onInput={function (event) { updateSource('xtreamSources', source.id, 'username', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label>Password<input type="password" value={source.password} autoComplete="new-password" placeholder={source.configured ? 'Saved securely — leave blank to keep' : 'Password'} onInput={function (event) { updateSource('xtreamSources', source.id, 'password', (event.currentTarget as HTMLInputElement).value); }} /></label>
                  <label class="settings-enabled"><input type="checkbox" checked={source.enabled} onChange={function (event) { updateSource('xtreamSources', source.id, 'enabled', (event.currentTarget as HTMLInputElement).checked); }} /> Enabled</label>
                  <button type="button" class="settings-remove" onClick={function () { removeSource('xtreamSources', source.id); }}>Remove</button>
                </div>;
              })}
            </section> : null}

            <div class="settings-footer"><button type="button" class="settings-cancel" onClick={props.onClose}>Close</button><button type="submit" class="settings-save" disabled={saving}>{saving ? 'Saving…' : 'Save settings'}</button></div>
          </div>
        </form>
      ) : null}
      {selectedMapCity ? <LocationMapPicker
        initial={{ lat: selectedMapCity.lat, lon: selectedMapCity.lon }}
        onCancel={function () { setMapCityIndex(null); }}
        onConfirm={function (point) { updateCityLocation(mapCityIndex as number, point); }}
      /> : null}
    </div>
  );
}
