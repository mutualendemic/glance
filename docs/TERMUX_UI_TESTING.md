# UI and Responsive Testing from Termux

This guide documents how to test Glance UI layouts in a Termux environment, including Android ARM64 devices where desktop Playwright's Chromium fallback cannot run directly. The workflow below uses Termux for the project and servers, a Debian `proot-distro` environment for Firefox, and Selenium to measure exact CSS viewport sizes.

It also avoids private project configuration: use a clean demo environment or leave `.env.local` unset for the test run.

## What This Validates

- Weather and stocks slides at iPad and phone viewport sizes
- Horizontal/vertical overflow of the active slide
- Elements extending outside the viewport
- Internal horizontally scrollable regions such as stock cards and weather city cards
- Screenshots for visual review

The established desktop screenshot script is [`scripts/screenshots.mjs`](../scripts/screenshots.mjs). It uses Chrome/Chromium and is the preferred method on macOS/Linux. Android/Termux may require the Firefox/Proot workflow below when Chromium is unavailable or incompatible.

## 1. Install Termux Dependencies

From the Termux shell:

```bash
pkg update
pkg install -y git nodejs python golang proot-distro
cd ~/pliik-workstation/projects/glance
npm install
```

Install Debian in Proot:

```bash
proot-distro install debian
proot-distro login debian -- bash -lc 'apt-get update'
```

## 2. Start the Glance Servers

Port 8080 may be occupied on a shared workstation. Use 8081 if necessary:

```bash
mkdir -p .pi-runtime

nohup env PORT=8081 npm run dev:api \
  > .pi-runtime/api.log 2>&1 & echo $! > .pi-runtime/api.pid

nohup env GLANCE_API_TARGET=http://127.0.0.1:8081 npm run dev \
  > .pi-runtime/vite.log 2>&1 & echo $! > .pi-runtime/vite.pid

curl -fsS http://127.0.0.1:5173/ >/dev/null
curl -fsS http://127.0.0.1:8081/api/auth
```

Stop them later with:

```bash
kill "$(cat .pi-runtime/vite.pid)" "$(cat .pi-runtime/api.pid)"
rm -rf .pi-runtime
```

Do not commit `.pi-runtime/`, browser downloads, screenshots used only for debugging, or Proot helper scripts.

## 3. Install Firefox and Selenium in Debian Proot

Firefox ESR provides a practical headless browser on this Termux/ARM64 setup:

```bash
proot-distro login debian -- bash -lc '
  apt-get update
  apt-get install -y firefox-esr curl python3-pip
  python3 -m pip install --break-system-packages selenium
'
```

Install geckodriver:

```bash
proot-distro login debian -- bash -lc '
  apt-get install -y curl ca-certificates
  curl -fsSL -o /tmp/geckodriver.tar.gz \
    https://github.com/mozilla/geckodriver/releases/download/v0.37.1/geckodriver-v0.37.1-linux-aarch64.tar.gz
  tar -xzf /tmp/geckodriver.tar.gz -C /usr/local/bin
  chmod +x /usr/local/bin/geckodriver
  geckodriver --version
'
```

Release URLs vary by architecture and geckodriver release. Use the matching `linux-aarch64` archive on ARM64 Termux/Proot. Firefox may require a newer geckodriver than an old distro package provides.

## 4. Create an Exact-Viewport Test Harness

Termux headless Firefox often adds window chrome or enforces a minimum window size. For exact CSS measurements, load Glance inside a fixed-size, borderless iframe served by the local Vite server.

A Python Selenium harness should:

1. Open `http://127.0.0.1:5173/` in headless Firefox.
2. Set `glance:activeSlide:v1` in `localStorage`:
   - `0` = Weather
   - `1` = Stocks
3. Create a full-size iframe with the target CSS width and height.
4. Switch Selenium into the iframe.
5. Wait for `.hero-temp` (weather) or `.stocks-hero-price` (stocks).
6. Measure `window.innerWidth`, `window.innerHeight`, scroll widths/heights, and each active-slide element's bounding rectangle.
7. Save a screenshot.

The validation used by this project checks these viewports:

| Name | Width | Height |
|---|---:|---:|
| iPad mini 2 | 1024 | 768 |
| iPad mini 6 | 1133 | 744 |
| Responsive boundary | 760 | 1024 |
| Phone | 414 | 896 |
| Small phone | 390 | 844 |

Example Selenium setup:

```python
from selenium import webdriver
from selenium.webdriver import FirefoxOptions
from selenium.webdriver.firefox.service import Service
from selenium.webdriver.support.ui import WebDriverWait

options = FirefoxOptions()
options.add_argument("-headless")
driver = webdriver.Firefox(
    options=options,
    service=Service(log_output="/dev/null"),
)
```

To change viewport size without depending on Firefox's outer window dimensions:

```javascript
const frame = document.createElement("iframe");
frame.id = "__glance_viewport__";
frame.style.cssText = "position:fixed;left:0;top:0;border:0;margin:0;padding:0;width:1024px;height:768px;";
frame.src = "http://127.0.0.1:5173/";
document.body.appendChild(frame);
```

Switch into it before measuring:

```python
driver.switch_to.frame(driver.find_element("id", "__glance_viewport__"))
WebDriverWait(driver, 30).until(
    lambda d: d.execute_script(
        "const e=document.querySelector(arguments[0]);"
        "return !!(e && e.getBoundingClientRect().width > 0);",
        ".hero-temp",
    )
)
```

## 5. Measure Layout Overflow

Run measurement in the iframe:

```javascript
const vw = window.innerWidth;
const vh = window.innerHeight;
const issues = [];

if (document.documentElement.scrollWidth > vw + 1)
  issues.push(`document horizontal overflow: ${document.documentElement.scrollWidth} > ${vw}`);

if (document.documentElement.scrollHeight > vh + 1)
  issues.push(`document vertical overflow: ${document.documentElement.scrollHeight} > ${vh}`);

for (const el of document.querySelectorAll(".carousel-slide *")) {
  const rect = el.getBoundingClientRect();
  if (rect.width < 2 || rect.height < 2) continue;

  const style = getComputedStyle(el);
  if (style.display === "none" || style.visibility === "hidden") continue;

  let parent = el.parentElement;
  let insideHorizontalScroller = false;
  while (parent) {
    const parentStyle = getComputedStyle(parent);
    if (["auto", "scroll"].includes(parentStyle.overflowX)) {
      insideHorizontalScroller = true;
      break;
    }
    parent = parent.parentElement;
  }

  if (!insideHorizontalScroller && (
    rect.left < -4 || rect.right > vw + 4 ||
    rect.top < -4 || rect.bottom > vh + 4
  )) {
    issues.push(`element escaped viewport: ${el.className || el.tagName}`);
  }
}

return { vw, vh, issues };
```

Interpretation:

- **Pass:** no document overflow and no active-slide element outside the viewport.
- **Expected:** an `.insights-band`, `.stocks-grid`, `.cities-grid`, or `.world-fx-row` may have internal scroll width larger than its container. It should be ignored if `overflow-x: auto/scroll` is present.
- **Failure:** a card or dashboard container extends outside the viewport, document-level overflow appears, or content is clipped from a container that is not meant to scroll.

## 6. Capture Screenshots

Capture each page after waiting for live data:

```python
driver.save_screenshot("weather-ipad-mini2-1024x768.png")
```

With WebDriver, a fixed iframe can be screenshot separately:

```python
frame = driver.find_element("id", "__glance_viewport__")
frame.screenshot("weather-ipad-mini2-1024x768.png")
```

Visual review should confirm:

- Weather: hero clock and temperature fit on the left/right; hourly ribbon is complete or deliberately scrollable; city cards fit at iPad sizes.
- Stocks: hero price and chart fit together; chart labels remain visible; watchlist cards are readable and deliberately scroll horizontally on phone widths.
- Both: the right rail stays inside the viewport and does not cover primary content.

## 7. Use the Existing Chrome Screenshot Harness When Chrome Exists

On macOS, Linux, Windows, or another environment with Chrome/Chromium:

```bash
npm run screenshots
npm run screenshots weather stocks
npm run screenshots -- --skip-build weather stocks
```

The script creates Retina screenshot JPEGs under `docs/screenshots/`.

On Android ARM64 in raw Termuserspace, Playwright may report an unsupported platform or download a Chromium build whose executable's ELF TLS segment is rejected by Android/Bionic (`executable's TLS segment is underaligned`). Do not treat that as an application failure. Use Firefox/Proot or run the Chrome screenshot script on a supported desktop host.

## 8. Final Build and API Checks

```bash
npm run build
npm run test:api
```

If responsive CSS changes are made:

1. Edit `src/styles/responsive.css` or the slide-specific stylesheet.
2. Rebuild the frontend.
3. Refresh the test harness and repeat iPad + phone viewports.
4. Review screenshots at 100% size before committing.
5. Commit only source/CSS/test documentation changes; exclude `.pi-runtime/`, `.pi-tools/`, downloaded browser archives, and debug screenshots.

## Troubleshooting

- **Port already in use:** use `PORT=8081` for the API and set `GLANCE_API_TARGET=http://127.0.0.1:8081` on Vite.
- **Page never becomes ready:** inspect `/api/auth`, `/api/weather`, and `/api/stocks`, and verify both servers are running.
- **Selenium cannot find geckodriver:** confirm `/usr/local/bin/geckodriver` exists inside Debian Proot.
- **Firefox fails in Proot:** install dependencies with `apt-get install -y libgtk-3-0 libdbus-glib-1-2`, then retry with `-headless --disable-dev-shm-usage`-style flags. Existing D-Bus/udev warnings are usually not fatal.
- **Chromium TLS/alignment crash:** use Firefox in Debian Proot or run Chromium on an x86_64 desktop host.
- **Horizontal clipping:** expected only for regions explicitly styled with `overflow-x: auto`. On a phone, stock cards and weather city cards are intended to swipe horizontally.

## Cleanup

Keep the repository source clean:

```bash
rm -rf .pi-runtime .pi-tools
```

Only remove `.pi-tools/` after saving or exporting any screenshots you want to keep. Remove `dist/` if it is untracked and no build artifact is needed.
