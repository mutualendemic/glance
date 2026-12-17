# Glance

An ambient personal wall dashboard PWA designed for an **iPad mini 2 (iOS 12.5.7, Landscape 1024×768)** — and modern iPads/desktops — with a **Go** API backend. Host it **locally on your LAN** or **serverless on Vercel**.

> [!TIP]
> Prefer a ready-built native iPad app instead of self-hosting? If you’d rather skip the Vercel setup, GitHub forks, and config files, I also built a native iPadOS version — [Solari: Always-On Display](https://apps.apple.com/us/app/solari-always-on-display/id6839708217) — that works out of the box. Zero hosting or API keys.

## Screenshots

Try the live [Glance demo](https://glance.flutu.eu) as an anonymous guest to explore the public slides without signing in. The checked-in dashboard images below are the existing 1024×768 landscape captures (Retina 2×). The screenshot script now targets 390×844 mobile portrait; run the command below to refresh the images. Stream capture waits up to 90 seconds for a decoded video frame, so it can take longer than the static dashboards.

| Weather | Stocks |
|---|---|
| ![Weather dashboard: live clock, current conditions, 24-hour ribbon, 5-day forecast, air quality, and multi-city cards](docs/screenshots/weather.jpg) | ![Stocks dashboard: selected symbol chart with timeframes and a 20-card watchlist](docs/screenshots/stocks.jpg) |
| **Calendar** (demo mode) | **World** |
| ![Calendar dashboard: month grid of color-coded Work, Personal, and Family events with public holidays from selected countries, today's agenda, and a trip countdown](docs/screenshots/calendar.jpg) | ![World dashboard: day/night map with city arcs, aurora oval, ISS orbit, earthquakes, and FX currency cards](docs/screenshots/world.jpg) |
| **Headlines** | **Photos** (demo mode) |
| ![Headlines dashboard: one column per RSS feed — Hacker News, Bay Area local news, and Chinese headlines](docs/screenshots/news.jpg) | ![Photos frame: full-bleed stock photo with capture date and location overlay](docs/screenshots/photos.jpg) |
| **Live Streams** (public anonymous playlist) | **Night Ambient** |
| [![Live streams dashboard: public M3UPT channel matrix with decoded video tiles](docs/screenshots/streams.png)](https://glance.flutu.eu) | ![Night ambient mode: minimal analog clock with ticking second hand alongside date, current weather, and sunrise countdown](docs/screenshots/ambient.jpg) |

Xtream Live TV is account/provider-configured and is not included in the anonymous public gallery.

---

## Quick Setup & Hosting

Glance works out of the box with live Weather, Stocks, and World data (no API keys required). Calendar, Photos, Headlines, and AI TL;DR summaries are optional and enabled via environment variables.

### 1. Choose How to Host

#### Option 1 — Host Locally (Mac / Linux / Raspberry Pi / Home LAN)

**Prerequisites:** [Node.js](https://nodejs.org/) 18+ and [Go](https://go.dev/dl/) 1.23+.

1. **Clone and install dependencies:**
   ```bash
   git clone https://github.com/hzqtc/glance.git
   cd glance
   npm install
   ```

2. **(Optional) Configure personal feeds & PIN:**
   Create a `.env.local` file in the project root (gitignored). See [Environment Variables](#environment-variables) below for all options. If `GLANCE_PASSCODE` is omitted locally, Glance opens directly without a PIN screen.
   ```bash
   cat <<'EOF' > .env.local
   # Optional: leave unset for open local access
   # GLANCE_PASSCODE=1234
   # GLANCE_SESSION_SECRET=$(openssl rand -hex 32)

   # Optional personal feeds
   # Public Portugal holidays: https://calendar.google.com/calendar/ical/pt.portuguese%23holiday%40group.v.calendar.google.com/public/basic.ics
   # CALENDAR_ICS_URLS=[{"name":"Feriados de Portugal","color":"#fbbf24","url":"https://calendar.google.com/calendar/ical/pt.portuguese%23holiday%40group.v.calendar.google.com/public/basic.ics"}]
   # PHOTOS_ALBUM_URLS=https://photos.app.goo.gl/...
   # NEWS_FEEDS=[{"name":"Krebs on Security","url":"https://krebsonsecurity.com/feed/"},{"name":"Quanta Magazine","url":"https://www.quantamagazine.org/feed/"},{"name":"Simon Willison","url":"https://simonwillison.net/atom/everything/"},{"name":"POLITICO Europe","url":"https://www.politico.eu/feed/"},{"name":"Google News Portugal","url":"https://news.google.com/rss/headlines/section/geo/Portugal?hl=pt-PT&gl=PT&ceid=PT:pt"},{"name":"Google News World","url":"https://news.google.com/rss/headlines/section/topic/WORLD?hl=pt-PT&gl=PT&ceid=PT:pt"},{"name":"Bloomberg","url":"https://feeds.bloomberg.com/markets/news.rss"}]
   # GEMINI_API_KEY=...
   EOF
   ```

3. **Start the backend API and frontend in two terminals:**
   - **For daily wall-display use (recommended for iPad mini 2 / Safari 12 over LAN):**
     ```bash
     # Terminal 1 — Go API (http://127.0.0.1:8080/api/*)
     npm run dev:api

     # Terminal 2 — Safari 12-compatible production build served on your LAN (port 4173)
     npm run build && npm run preview
     ```
     Open `http://<your-computer-lan-ip>:4173` on your iPad (or `http://localhost:4173` on the same machine). Vite automatically proxies `/api/*` to the Go server on `127.0.0.1:8080`.

   - **For active development with live reload (Mac / modern browsers):**
     ```bash
     # Terminal 1 — Go API (reads config/dashboard.config.json live on every request)
     npm run dev:api

     # Terminal 2 — Vite dev server with HMR (port 4173)
     npm run dev
     ```
     Open `http://localhost:4173`.

---

#### Option 2 — Host on Vercel (Recommended for 24/7 Cloud Hosting)

Vercel builds the frontend and deploys every Go handler in `api/` as a serverless function automatically using [`vercel.json`](./vercel.json) and [`go.mod`](./go.mod).

**A. GitHub Auto-Deploy (easiest):**
1. Fork or push this repository to your GitHub account.
2. Create a MongoDB Atlas database and allow connections from Vercel (Atlas `0.0.0.0/0` is convenient but broad; use your organization's preferred network policy).
3. In Google Cloud Console, configure the OAuth consent screen and create a **Web application** OAuth client. Add this exact redirect URI under **Authorized redirect URIs**: `https://<your-vercel-domain>/api/auth?action=google_callback`.
4. Go to [vercel.com/new](https://vercel.com/new) and import the repository. In **Project Settings → Environment Variables**, add:
   - `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` from Google Cloud.
   - `GOOGLE_REDIRECT_URL` — the exact same callback URL registered with Google.
   - `MONGODB_URI` — your Atlas connection string; optionally set `MONGODB_DATABASE` (defaults to `glance`).
   - `GLANCE_SESSION_SECRET` — generate with `openssl rand -hex 32`.
   - `CONFIG_ENCRYPTION_KEY` — generate a separate key with `openssl rand -hex 32`.
   > Keep both secrets private and do not reuse the same value. Google auth mode fails closed when OAuth, MongoDB, or encryption configuration is missing.
5. Optionally add `GEMINI_API_KEY`, `GEMINI_MODEL`, `CALENDAR_ICS_URLS`, and `PHOTOS_ALBUM_URLS`. RSS/M3U defaults are copied into new accounts; users manage their personal RSS/M3U/Xtream sources from Dashboard settings. Server-wide `XTREAM_*` variables are not used for Google-authenticated accounts.
6. Click **Deploy**. Each Google account gets isolated settings and encrypted source URLs/credentials in MongoDB.

**B. Vercel CLI:**
```bash
npx vercel login
npx vercel link
npx vercel env add GOOGLE_CLIENT_ID production
npx vercel env add GOOGLE_CLIENT_SECRET production
npx vercel env add GOOGLE_REDIRECT_URL production
npx vercel env add MONGODB_URI production
npx vercel env add GLANCE_SESSION_SECRET production
npx vercel env add CONFIG_ENCRYPTION_KEY production
npx vercel --prod
```

> **Vercel Go layout note:** Vercel turns every `.go` file in `api/` into an independent serverless function, so every file in `api/` must export an HTTP handler. Shared Go helpers live in packages outside `api/` (like `auth/` and `config/`).

---

### 2. Environment Variables

Set these in `.env.local` (for local hosting) or **Project Settings → Environment Variables** (for Vercel):

| Variable | Required | Description |
|---|---|---|
| `GOOGLE_CLIENT_ID` | Multi-user hosting | Google OAuth Web client ID. Set with `GOOGLE_CLIENT_SECRET` to enable Google sign-in. |
| `GOOGLE_CLIENT_SECRET` | Multi-user hosting | Google OAuth Web client secret. |
| `GOOGLE_REDIRECT_URL` | Multi-user hosting | Exact callback URL registered in Google Cloud, e.g. `https://your-domain.vercel.app/api/auth?action=google_callback`. |
| `MONGODB_URI` | Multi-user hosting | MongoDB connection URI used for per-account settings. |
| `MONGODB_DATABASE` | Optional | MongoDB database name (default `glance`). |
| `CONFIG_ENCRYPTION_KEY` | Multi-user hosting | Independent 32-byte key encoded as hex/base64 (`openssl rand -hex 32`) for AES-GCM encryption of user RSS/M3U URLs and Xtream credentials. Rotating it makes stored sources unreadable. |
| `GLANCE_SESSION_SECRET` | Authenticated hosting | Independent random 32+ character key (`openssl rand -hex 32`) for signed HttpOnly sessions and OAuth-state protection. Rotating it logs out all users. |
| `GLANCE_PASSCODE` | Optional | Legacy single-device PIN mode. Leave unset when using Google sign-in. Optional locally; unset means open local access. |
| `CALENDAR_ICS_URLS` | Optional | Public or private `.ics` / `webcal://` calendar URL(s). Accepts a single URL, comma/newline-separated URLs, or a color-coded JSON array: `[{"name":"Personal","color":"#38bdf8","url":"https://..."}]`. Alias: `CALENDAR_ICS_URL`. |
| `PHOTOS_ALBUM_URLS` | Optional | One or more Google Photos link-shared album URLs (comma/newline-separated or JSON array). Alias: `PHOTOS_ALBUM_URL`. |
| `NEWS_FEEDS` | Optional | JSON array of up to 4 RSS/Atom feeds (one column each), e.g. `[{"name":"Hacker News","url":"https://news.ycombinator.com/rss"}]`. |
| `GEMINI_API_KEY` | Optional | Free key from [Google AI Studio](https://aistudio.google.com/apikey) to enable 2–3 sentence AI TL;DR summaries in the Headlines popover. |
| `GEMINI_MODEL` | Optional | Override the Gemini model used by `/api/summary` (default: `gemini-flash-lite-latest`). |

<details>
<summary>Example <code>NEWS_FEEDS</code> &amp; useful RSS URLs</summary>

```env
NEWS_FEEDS=[{"name":"Krebs on Security","url":"https://krebsonsecurity.com/feed/"},{"name":"Quanta Magazine","url":"https://www.quantamagazine.org/feed/"},{"name":"Simon Willison","url":"https://simonwillison.net/atom/everything/"},{"name":"POLITICO Europe","url":"https://www.politico.eu/feed/"},{"name":"Google News Portugal","url":"https://news.google.com/rss/headlines/section/geo/Portugal?hl=pt-PT&gl=PT&ceid=PT:pt"},{"name":"Google News World","url":"https://news.google.com/rss/headlines/section/topic/WORLD?hl=pt-PT&gl=PT&ceid=PT:pt"},{"name":"Bloomberg","url":"https://feeds.bloomberg.com/markets/news.rss"}]
```

- **Local news for any city:** `https://news.google.com/rss/headlines/section/geo/<City>%2C%20<Region>?hl=en-US&gl=US&ceid=US:en`
- **Chinese-language feeds:** 中新网 要闻 (`chinanews.com.cn/rss/importnews.xml`) or 滚动 (`…/scroll-news.xml`), 纽约时报中文网 (`cn.nytimes.com/rss/`), DW 中文 (`rss.dw.com/rdf/rss-chi-all`), RFI 中文 (`rfi.fr/cn/rss`), 人民网 时政 (`people.com.cn/rss/politics.xml`).

</details>

---

### 3. Customize `config/dashboard.config.json`

Edit [`config/dashboard.config.json`](./config/dashboard.config.json) to set your Home city (first in `cities`), additional world cities, units (`"F"` or `"C"`), clock format (`"12h"` or `"24h"`), night dimming/ambient hours, carousel schedule, stock watchlist, and Photos frame holiday themes:

```json
{
  "units": "C",
  "timeFormat": "24h",
  "idleResetSeconds": 60,
  "nightMode": { "enabled": true, "startHour": 23, "endHour": 7, "dimOpacity": 0.55 },
  "ambient": { "enabled": true, "resumeAfterSeconds": 60 },
  "photos": {
    "slideIntervalSeconds": 15,
    "holidayThemes": {
      "lunar-new-year": { "enabled": true, "start": "lunar-12-23", "end": "lunar-01-07" },
      "halloween": { "enabled": true, "start": "10-17", "end": "10-31" },
      "christmas": { "enabled": true, "start": "thanksgiving+4d", "end": "12-26" }
    }
  },
  "cities": [
    { "id": "oeiras", "name": "Oeiras", "region": "Lisbon, Portugal", "lat": 38.6979, "lon": -9.3017, "timezone": "Europe/Lisbon" },
    { "id": "paris", "name": "Paris", "region": "France", "lat": 48.8566, "lon": 2.3522, "timezone": "Europe/Paris" },
    { "id": "shanghai", "name": "Shanghai", "region": "China", "lat": 31.2304, "lon": 121.4737, "timezone": "Asia/Shanghai" },
    { "id": "tokyo", "name": "Tokyo", "region": "Japan", "lat": 35.6762, "lon": 139.6503, "timezone": "Asia/Tokyo" }
  ],
  "stocks": {
    "defaultRange": "1d",
    "symbols": [
      { "symbol": "GOOG", "label": "GOOG", "name": "Alphabet", "format": "currency" },
      { "symbol": "NVDA", "label": "NVDA", "name": "NVIDIA", "format": "currency" },
      { "symbol": "^GSPC", "label": "S&P 500", "name": "S&P 500 Index", "format": "points" },
      { "symbol": "^TNX", "label": "10Y Bond", "name": "US 10Y Treasury Yield", "format": "yield" }
    ]
  }
}
```

Each of the 15 built-in US & Chinese holiday themes under `photos.holidayThemes` (`lunar-new-year`, `lantern`, `dragon-boat`, `qixi`, `mid-autumn`, `new-year`, `valentines`, `st-patricks`, `easter`, `mothers-day`, `fathers-day`, `independence`, `halloween`, `thanksgiving`, `christmas`) can be toggled with `"enabled": true/false` and given custom `start`/`end` dates using `"MM-DD"`, `"YYYY-MM-DD"`, `"lunar-MM-DD"`, or floating holiday anchors like `"easter-7d"`, `"mothers-day-3d"`, `"fathers-day-3d"`, or `"thanksgiving+4d"`.

---

### 4. Wall-Mounted iPad Setup

1. Open your Vercel `https://...` URL (or local `http://<lan-ip>:4173`) in **Safari** on the iPad.
2. Tap **Share → Add to Home Screen** and launch **Glance** from the Home Screen for full-screen PWA mode.
3. On an older **iPad mini 2**, tap the top-center **Motion** icon once to switch to **Static** sky mode (saved per device so the A7 stays cool 24/7).
4. Set **Settings → Display & Brightness → Auto-Lock → Never** (and optionally enable **Do Not Disturb** or **Guided Access**).

---

## Features

- **Google Sign-In & Per-Account Settings:** OAuth-protected accounts with settings stored by Google subject ID in MongoDB. Cities, stocks, RSS and M3U sources are account-specific; Xtream credentials are encrypted at rest. Direct Xtream playback URLs in authenticated channel responses include that account's provider credentials so media can flow browser-to-provider. Legacy PIN mode remains available for single-device installs.
- **Vertical Auto-Rotating Carousel (Weather ↕ Stocks ↕ Calendar ↕ World ↕ Headlines ↕ Photos ↕ Live Streams ↕ Xtream):** Cycles through enabled slides using `carousel.schedule` or the global `carousel.intervalSeconds` fallback (30s by default). Per-slide durations are configurable; selecting a page in the side rail starts its timer without pausing rotation. Other manual activity pauses rotation for `carousel.manualPauseSeconds` (60s).
- **Weather Dashboard (Slide 1):** Solar-elevation atmospheric sky canvas + vector SVG Moon phase, adaptive Day/Twilight/Night themes, 24-hour scrollable ribbon, 5-day forecast with Low→High range bars, US AQI / UV / Sunrise-Sunset, and tappable multi-city cards.
- **Stocks Dashboard (Slide 2):** Selected symbol hero with interactive scrubbable SVG area chart across 9 timeframes (`1D`–`ALL`), `$`/`%`/Market Cap card metric switcher, 20-card 4×5 watchlist grid, and smart market-hours polling (2m open / 15m closed).
- **Calendar Dashboard (Slide 3):** Swipeable Monday–Sunday month grid with selectable country public holidays (Portugal selected by default), month/year navigation, next-trip or holiday countdown, scrollable day agenda with `"NOW"` badges, and private `.ics` sync. Choose one or more holiday countries in Dashboard settings.
- **World Dashboard (Slide 4):** Equirectangular day/night map centered on Home with tappable **Sun** (subsolar coords, declination, Home sunrise–sunset), **Moon** (phase, illumination, sublunar coords, lunar day, tide regime), **Aurora ovals** (NOAA SWPC Kp-scaled width & color depth), **ISS** live orbit & footprint, **USGS M4.5+ earthquakes**, **active tropical cyclones** (NHC + GDACS), and city-derived **FX currency cards** (or custom `world.fxPairs`).
- **Headlines Dashboard (Slide 5):** Up to 4 RSS/Atom feeds in equal columns; tap any item for a summary, QR code to open on your phone, and optional Gemini AI TL;DR.
- **Photos Frame (Slide 6):** Full-bleed aspect-ratio-aware smart collages from Google Photos shared albums with EXIF date/location overlay, seasonal US & Chinese holiday ornaments, and tap/swipe navigation.
- **Live Streams (Slide 7):** Responsive HLS/DASH matrix from the selected per-account M3U playlist (new accounts start with the public M3UPT playlist). Sources are checked and unavailable channels are filtered; swipe between channel groups. Playback is muted by default with a pause control and one-stream-at-a-time audio. Anonymous guest access uses the public demo playlist when enabled by the deployment.
- **Xtream Live TV & EPG (Slide 8):** Each Google account can add and select its own Xtream providers in Dashboard settings. Credentials are encrypted in MongoDB; authenticated channel responses include direct provider playback URLs, so the selected account's credentials are available to its browser and provider requests go directly from the browser to the provider. Providers must allow browser playback (including CORS for HLS). Selecting a category loads EPG for its channels (three requests at a time), shows current programmes, and caches guide data per provider in browser storage. Legacy PIN/local installs may continue to use server-wide `XTREAM_*` environment variables.
- **Night Ambient Mode:** During `nightMode` hours (11 PM–7 AM default), shows a dimmed analog clock with ticking second hand, date, Home weather, and sunrise countdown with subtle anti-burn-in pixel drift; pauses background timers and canvas animation until tapped.
- **24/7 iPad mini 2 (iOS 12) Stability:** Preact + Vite classic ES5 Safari 12 bundle (~127 KB gzipped + ~21 KB polyfills, no `<script type="module">` traps), offline `localStorage`/Service Worker resilience, auto-reload on new deployments, and a silent daily 3:30 AM reload.

---

## Preview & Demo Modes

Append `?demo=<mode>` to the URL to preview states immediately:
- **Weather & sky:** `?demo=night`, `?demo=day`, `?demo=sunset`, `?demo=rain`, `?demo=snow`, `?demo=storm`, `?demo=fog`, `?demo=cloudy`, `?demo=wind`
- **Night ambient:** `?demo=ambient` (shows the night ambient clock at any hour)
- **Calendar:** `?demo=calendar` (serves 3 generated sample calendars — Work, Personal, Family — with recurring events and a trip countdown through the real `.ics` pipeline)
- **Photos:** `?demo=photos` (uses 15 bundled stock photos from [`public/demo/photos/`](./public/demo/photos/); see [CREDITS](./public/demo/photos/CREDITS.md))
- **Holiday ornaments:** `?holiday=<id>` (e.g. `?holiday=christmas`, `?holiday=lunar-new-year`) previews any theme immediately; `?holiday=off` hides ornaments.

---

## Architecture

- **Frontend (`src/`):** Preact + TypeScript + Safari 12-safe CSS + 2D `<canvas>` weather backdrop and vector SVG charts/maps.
- **Shared Config (`config/`):** Embeds `config/dashboard.config.json` via `//go:embed` for Vercel while supporting live-from-disk overrides in local dev.
- **Go API (`api/`, `auth/`, `userdata/`):** Handlers for `/api/auth`, `/api/settings`, `/api/weather`, `/api/stocks`, `/api/calendar`, `/api/photos`, `/api/world`, `/api/news`, `/api/summary`, `/api/streams`, and `/api/xtream`. MongoDB stores account-specific settings; private source URLs and provider credentials are encrypted with AES-GCM.
- **Local Dev Server (`cmd/devserver/main.go`):** Mounts all `/api/*` handlers on `127.0.0.1:8080`, loads `.env.local`/`.env`, and reads `config/dashboard.config.json` live from disk.

## Tests, Build & Screenshots

```bash
npm run test:api     # Go unit tests
npm run build        # TypeScript check + Vite Safari 12 production build
npm run screenshots  # Refresh docs/screenshots/*.jpg using local servers + headless Chrome; stream capture waits for a decoded frame
```

- For Android/Termux viewport testing and screenshot setup, see [UI and Responsive Testing from Termux](docs/TERMUX_UI_TESTING.md).
