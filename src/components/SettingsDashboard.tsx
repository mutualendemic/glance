import { useEffect, useState } from 'preact/hooks';

interface CitySetting { id: string; name: string; region: string; lat: number; lon: number; timezone: string; }
interface StockSetting { symbol: string; label: string; name: string; format: 'currency' | 'points' | 'yield'; }
interface SourceSetting { id: string; name: string; enabled: boolean; configured: boolean; url: string; }
interface XtreamSetting { id: string; name: string; enabled: boolean; configured: boolean; baseUrl: string; username: string; password: string; }
interface SettingsForm {
  units: 'C' | 'F'; timeFormat: '12h' | '24h'; cities: CitySetting[];
  stocks: { defaultRange: string; symbols: StockSetting[] };
  feeds: SourceSetting[]; m3uSources: SourceSetting[]; xtreamSources: XtreamSetting[];
}
interface SettingsDashboardProps { onClose: () => void; onSaved: () => void; onUnauthorized: () => void; }

function makeId(prefix: string): string {
  return prefix + '-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 8);
}

function blankSettings(): SettingsForm {
  return { units: 'C', timeFormat: '24h', cities: [], stocks: { defaultRange: '1d', symbols: [] }, feeds: [], m3uSources: [], xtreamSources: [] };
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

  function applyView(view: any) {
    setForm({
      units: view.units === 'F' ? 'F' : 'C',
      timeFormat: view.timeFormat === '12h' ? '12h' : '24h',
      cities: Array.isArray(view.cities) ? view.cities : [],
      stocks: view.stocks || { defaultRange: '1d', symbols: [] },
      feeds: (view.feeds || []).map(function (source: any) { return { ...source, url: '' }; }),
      m3uSources: (view.m3uSources || []).map(function (source: any) { return { ...source, url: '' }; }),
      xtreamSources: (view.xtreamSources || []).map(function (source: any) { return { ...source, baseUrl: '', username: '', password: '' }; }),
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
      .then(function (payload) {
        if (cancelled) return;
        applyView(payload);
      })
      .catch(function (err) {
        if (cancelled) return;
        if (err && String(err.message).indexOf('Google sign-in') >= 0) props.onUnauthorized();
        setError(err instanceof Error ? err.message : 'Unable to load settings.');
      })
      .then(function () { if (!cancelled) setLoading(false); });
    return function () { cancelled = true; };
  }, []);

  function updateSource(key: 'feeds' | 'm3uSources' | 'xtreamSources', id: string, field: string, value: string | boolean) {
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
        next.xtreamSources = previous.xtreamSources.concat([{ id: makeId('xtream'), name: '', enabled: true, configured: false, baseUrl: '', username: '', password: '' }]);
      } else {
        var entry: SourceSetting = { id: makeId(kind), name: '', enabled: true, configured: false, url: '' };
        next[kind] = previous[kind].concat([entry]);
      }
      return next;
    });
  }

  function removeSource(kind: 'feeds' | 'm3uSources' | 'xtreamSources', id: string) {
    setForm(function (previous) {
      var next = Object.assign({}, previous);
      next[kind] = (previous[kind] as any[]).filter(function (source: any) { return source.id !== id; }) as any;
      return next;
    });
  }

  function updateCity(index: number, field: keyof CitySetting, value: string) {
    setForm(function (previous) {
      var cities = previous.cities.slice();
      var nextCity = Object.assign({}, cities[index]);
      if (field === 'lat' || field === 'lon') (nextCity as any)[field] = value === '' ? 0 : Number(value);
      else (nextCity as any)[field] = value;
      cities[index] = nextCity;
      return Object.assign({}, previous, { cities: cities });
    });
  }

  function updateStock(index: number, field: keyof StockSetting, value: string) {
    setForm(function (previous) {
      var symbols = previous.stocks.symbols.slice();
      symbols[index] = Object.assign({}, symbols[index], { [field]: value });
      return Object.assign({}, previous, { stocks: Object.assign({}, previous.stocks, { symbols: symbols }) });
    });
  }

  function addCity() {
    setForm(function (previous) {
      return Object.assign({}, previous, { cities: previous.cities.concat([{ id: makeId('city'), name: '', region: '', lat: 0, lon: 0, timezone: 'Europe/Lisbon' }]) });
    });
  }

  function removeCity(index: number) {
    setForm(function (previous) { return Object.assign({}, previous, { cities: previous.cities.filter(function (_city, i) { return i !== index; }) }); });
  }

  function addStock() {
    setForm(function (previous) {
      return Object.assign({}, previous, { stocks: Object.assign({}, previous.stocks, { symbols: previous.stocks.symbols.concat([{ symbol: '', label: '', name: '', format: 'currency' as const }]) }) });
    });
  }

  function removeStock(index: number) {
    setForm(function (previous) { return Object.assign({}, previous, { stocks: Object.assign({}, previous.stocks, { symbols: previous.stocks.symbols.filter(function (_stock, i) { return i !== index; }) }) }); });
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
          <section class="settings-section">
            <div class="settings-section-heading"><div><h2>Dashboard basics</h2><p>Units and clock format for your account.</p></div></div>
            <div class="settings-inline-fields">
              <label>Temperature<select value={form.units} onChange={function (e) { setForm(Object.assign({}, form, { units: (e.currentTarget as HTMLSelectElement).value as 'C' | 'F' })); }}><option value="C">Celsius</option><option value="F">Fahrenheit</option></select></label>
              <label>Clock<select value={form.timeFormat} onChange={function (e) { setForm(Object.assign({}, form, { timeFormat: (e.currentTarget as HTMLSelectElement).value as '12h' | '24h' })); }}><option value="24h">24-hour</option><option value="12h">12-hour</option></select></label>
            </div>
          </section>

          <section class="settings-section">
            <div class="settings-section-heading"><div><h2>Cities</h2><p>Weather, clocks, and world-map locations.</p></div><button type="button" class="settings-add" onClick={addCity}>Add city</button></div>
            {form.cities.map(function (city, index) {
              return <div class="settings-row settings-city-row" key={city.id}>
                <label>Name<input value={city.name} onInput={function (e) { updateCity(index, 'name', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Region<input value={city.region} onInput={function (e) { updateCity(index, 'region', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Latitude<input type="number" step="any" value={city.lat} onInput={function (e) { updateCity(index, 'lat', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Longitude<input type="number" step="any" value={city.lon} onInput={function (e) { updateCity(index, 'lon', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Timezone<input value={city.timezone} onInput={function (e) { updateCity(index, 'timezone', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <button type="button" class="settings-remove" onClick={function () { removeCity(index); }} aria-label="Remove city">Remove</button>
              </div>;
            })}
          </section>

          <section class="settings-section">
            <div class="settings-section-heading"><div><h2>RSS sources</h2><p>Saved URLs are encrypted and never returned to the browser. Leave a saved URL blank to keep it.</p></div><button type="button" class="settings-add" onClick={function () { addSource('feeds'); }}>Add RSS</button></div>
            {form.feeds.map(function (source) {
              return <div class="settings-row settings-source-row" key={source.id}>
                <label>Name<input value={source.name} onInput={function (e) { updateSource('feeds', source.id, 'name', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label class="settings-url-field">Feed URL<input type="url" value={source.url} placeholder={source.configured ? 'Saved securely — enter a new URL to replace' : 'https://example.com/feed.xml'} onInput={function (e) { updateSource('feeds', source.id, 'url', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label class="settings-enabled"><input type="checkbox" checked={source.enabled} onChange={function (e) { updateSource('feeds', source.id, 'enabled', (e.currentTarget as HTMLInputElement).checked); }} /> Enabled</label>
                <button type="button" class="settings-remove" onClick={function () { removeSource('feeds', source.id); }}>Remove</button>
              </div>;
            })}
          </section>

          <section class="settings-section">
            <div class="settings-section-heading"><div><h2>M3U sources</h2><p>Playlist URLs are encrypted at rest; provider credentials are not shown after saving.</p></div><button type="button" class="settings-add" onClick={function () { addSource('m3uSources'); }}>Add M3U</button></div>
            {form.m3uSources.map(function (source) {
              return <div class="settings-row settings-source-row" key={source.id}>
                <label>Name<input value={source.name} onInput={function (e) { updateSource('m3uSources', source.id, 'name', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label class="settings-url-field">Playlist URL<input type="url" value={source.url} placeholder={source.configured ? 'Saved securely — enter a new URL to replace' : 'https://example.com/playlist.m3u'} onInput={function (e) { updateSource('m3uSources', source.id, 'url', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label class="settings-enabled"><input type="checkbox" checked={source.enabled} onChange={function (e) { updateSource('m3uSources', source.id, 'enabled', (e.currentTarget as HTMLInputElement).checked); }} /> Enabled</label>
                <button type="button" class="settings-remove" onClick={function () { removeSource('m3uSources', source.id); }}>Remove</button>
              </div>;
            })}
          </section>

          <section class="settings-section">
            <div class="settings-section-heading"><div><h2>Xtream Codes</h2><p>New accounts start with no Xtream sources. Credentials are encrypted in MongoDB and not returned to the browser.</p></div><button type="button" class="settings-add" onClick={function () { addSource('xtreamSources'); }}>Add provider</button></div>
            {form.xtreamSources.length === 0 ? <div class="settings-empty">No Xtream providers configured.</div> : null}
            {form.xtreamSources.map(function (source) {
              return <div class="settings-row settings-xtream-row" key={source.id}>
                <label>Name<input value={source.name} onInput={function (e) { updateSource('xtreamSources', source.id, 'name', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Base URL<input type="url" value={source.baseUrl} placeholder={source.configured ? 'Saved securely — leave blank to keep' : 'https://provider.example:8080'} onInput={function (e) { updateSource('xtreamSources', source.id, 'baseUrl', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Username<input value={source.username} autoComplete="off" placeholder={source.configured ? 'Saved securely — leave blank to keep' : 'Username'} onInput={function (e) { updateSource('xtreamSources', source.id, 'username', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Password<input type="password" value={source.password} autoComplete="new-password" placeholder={source.configured ? 'Saved securely — leave blank to keep' : 'Password'} onInput={function (e) { updateSource('xtreamSources', source.id, 'password', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label class="settings-enabled"><input type="checkbox" checked={source.enabled} onChange={function (e) { updateSource('xtreamSources', source.id, 'enabled', (e.currentTarget as HTMLInputElement).checked); }} /> Enabled</label>
                <button type="button" class="settings-remove" onClick={function () { removeSource('xtreamSources', source.id); }}>Remove</button>
              </div>;
            })}
          </section>

          <section class="settings-section">
            <div class="settings-section-heading"><div><h2>Stocks</h2><p>Symbols shown in your watchlist and charts.</p></div><button type="button" class="settings-add" onClick={addStock}>Add stock</button></div>
            {form.stocks.symbols.map(function (stock, index) {
              return <div class="settings-row settings-stock-row" key={stock.symbol + '-' + String(index)}>
                <label>Symbol<input value={stock.symbol} onInput={function (e) { updateStock(index, 'symbol', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Label<input value={stock.label} onInput={function (e) { updateStock(index, 'label', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Name<input value={stock.name} onInput={function (e) { updateStock(index, 'name', (e.currentTarget as HTMLInputElement).value); }} /></label>
                <label>Format<select value={stock.format} onChange={function (e) { updateStock(index, 'format', (e.currentTarget as HTMLSelectElement).value); }}><option value="currency">Currency</option><option value="points">Points</option><option value="yield">Yield</option></select></label>
                <button type="button" class="settings-remove" onClick={function () { removeStock(index); }}>Remove</button>
              </div>;
            })}
          </section>

          <div class="settings-footer"><button type="button" class="settings-cancel" onClick={props.onClose}>Close</button><button type="submit" class="settings-save" disabled={saving}>{saving ? 'Saving…' : 'Save settings'}</button></div>
        </form>
      ) : null}
    </div>
  );
}
