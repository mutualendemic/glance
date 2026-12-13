import type { CityWeather, TempUnit, TimeFormat } from '../types';
import { formatHourlyLabel, formatWeekdayFromISO } from '../utils/time';
import { buildMoonLitPath, describeMoonPhase } from '../utils/astronomy';
import {
  describeAQI,
  describeDewPoint,
  describePM25,
  describeUV,
  describeWMO,
  formatConditionsSummary,
  formatDailySummary,
  formatTemp,
  formatWeekOutlook,
  formatWind,
} from '../utils/weather';
import { WeatherIcon } from './WeatherIcon';

interface InsightsBandProps {
  weather: CityWeather | undefined;
  units: TempUnit;
  timeFormat: TimeFormat;
  moonPhase: number;
}

export function InsightsBand(props: InsightsBandProps) {
  var weather = props.weather;
  if (!weather) {
    return null;
  }

  var daily = weather.daily ? weather.daily.slice(0, 5) : [];
  var weekMin = 999;
  var weekMax = -999;
  for (var i = 0; i < daily.length; i++) {
    if (daily[i].lowC < weekMin) weekMin = daily[i].lowC;
    if (daily[i].highC > weekMax) weekMax = daily[i].highC;
  }
  var weekSpan = Math.max(1, weekMax - weekMin);

  var aqiVal = typeof weather.usAqi === 'number' ? weather.usAqi : null;
  var aqiDesc = aqiVal !== null ? describeAQI(aqiVal) : null;
  var pm25Val = typeof weather.pm25 === 'number' ? weather.pm25 : null;
  var pm25Desc = pm25Val !== null ? describePM25(pm25Val) : null;
  var pm25Text =
    pm25Val !== null
      ? pm25Val < 10
        ? pm25Val.toFixed(1)
        : String(Math.round(pm25Val))
      : null;

  var showUV = weather.isDay;
  var uvVal =
    typeof weather.uvIndex === 'number'
      ? weather.uvIndex
      : daily.length > 0
        ? daily[0].uvIndexMax
        : null;
  var uvDesc = uvVal !== null ? describeUV(uvVal) : null;
  var dewVal = typeof weather.dewPointC === 'number' ? weather.dewPointC : null;
  var dewDesc = dewVal !== null ? describeDewPoint(dewVal) : null;

  // Today's rain total / sunshine hours sit in the Air & Conditions bottom row;
  // low-visibility notes sit in its header, and the forecast card gets the week outlook.
  var todayStat = formatDailySummary(
    weather.precipSumMm,
    weather.sunshineSeconds,
    props.units
  );
  var conditionsSummary = formatConditionsSummary(weather, props.units);
  var weekOutlook = formatWeekOutlook(daily, props.units);
  var moon = describeMoonPhase(props.moonPhase);
  var tides = weather.tides ? weather.tides.slice(0, 3) : [];

  return (
    <section class="insights-band" aria-label="5-day forecast and air conditions">
      <div class="insights-card insights-forecast">
        <div class="insights-header">
          <span class="insights-title">5-Day Forecast</span>
          {weekOutlook ? <span class="insights-sub">{weekOutlook}</span> : null}
        </div>

        <div class="daily-grid">
          {daily.map(function (day, idx) {
            var desc = describeWMO(day.weatherCode);
            var leftPct = Math.round(((day.lowC - weekMin) / weekSpan) * 100);
            var widthPct = Math.max(
              14,
              Math.round(((day.highC - day.lowC) / weekSpan) * 100)
            );
            if (leftPct + widthPct > 100) {
              widthPct = 100 - leftPct;
            }

            var precipAmt = '';
            if (typeof day.precipSumMm === 'number' && day.precipSumMm > 0) {
              if (props.units === 'F') {
                var inches = day.precipSumMm / 25.4;
                if (inches >= 0.05) {
                  precipAmt = inches.toFixed(1) + '"';
                }
              } else if (day.precipSumMm >= 0.5) {
                precipAmt =
                  day.precipSumMm >= 10
                    ? String(Math.round(day.precipSumMm)) + 'mm'
                    : day.precipSumMm.toFixed(1) + 'mm';
              }
            }
            var showProb =
              day.precipProbMax >= 20 || (Boolean(precipAmt) && day.precipProbMax > 0);
            var precipText = showProb
              ? String(day.precipProbMax) + '%' + (precipAmt ? ' · ' + precipAmt : '')
              : precipAmt || '\u00A0';

            return (
              <div class="daily-col" key={day.date}>
                <div class={idx === 0 ? 'daily-day daily-day-today' : 'daily-day'}>
                  {formatWeekdayFromISO(day.date, idx === 0)}
                </div>
                <div class="daily-icon-wrap">
                  <WeatherIcon kind={desc.kind} isDay={true} size={28} />
                </div>
                <div class="daily-precip">{precipText}</div>
                <div class="daily-bar-track">
                  <div
                    class="daily-bar-fill"
                    style={{
                      left: String(leftPct) + '%',
                      width: String(widthPct) + '%',
                    }}
                  />
                </div>
                <div class="daily-temps">
                  <span class="daily-low">{formatTemp(day.lowC, props.units)}</span>
                  <span class="daily-temp-sep" aria-hidden="true">/</span>
                  <span class="daily-high">{formatTemp(day.highC, props.units)}</span>
                </div>
              </div>
            );
          })}
        </div>
      </div>

      <div class="insights-card insights-atmosphere">
        <div class="insights-header">
          <span class="insights-title">Air &amp; Conditions</span>
          {conditionsSummary ? (
            <span class="insights-sub">{conditionsSummary}</span>
          ) : null}
        </div>

        <div class="atmos-metrics">
          <div class="atmos-metric-box">
            <div class="atmos-metric-label">Air Quality</div>
            {aqiVal !== null && aqiDesc ? (
              <div class="atmos-metric-value-row">
                <span
                  class="metric-dot"
                  style={{ backgroundColor: aqiDesc.color }}
                />
                <span class="atmos-metric-num">{aqiVal}</span>
                <span class="atmos-metric-tag">{aqiDesc.label}</span>
              </div>
            ) : (
              <div class="atmos-metric-value-row">
                <span class="atmos-metric-tag">Unavailable</span>
              </div>
            )}
          </div>

          <div class="atmos-metric-divider" />

          <div class="atmos-metric-box">
            <div class="atmos-metric-label">
              PM2.5
              <span class="atmos-metric-inline-sub"> µg/m³</span>
            </div>
            {pm25Text !== null && pm25Desc ? (
              <div class="atmos-metric-value-row">
                <span
                  class="metric-dot"
                  style={{ backgroundColor: pm25Desc.color }}
                />
                <span class="atmos-metric-num">{pm25Text}</span>
                <span class="atmos-metric-tag">{pm25Desc.label}</span>
              </div>
            ) : (
              <div class="atmos-metric-value-row">
                <span class="atmos-metric-tag">—</span>
              </div>
            )}
          </div>
        </div>

        <div class="daylight-block">
          <div class="daylight-row">
            <div class="daylight-item">
              <span class="daylight-item-label">
                {showUV ? 'UV Index' : 'Dew Point'}
              </span>
              {showUV ? (
                uvVal !== null && uvDesc ? (
                  <span class="daylight-item-value daylight-item-value-rated">
                    <span
                      class="daylight-metric-dot"
                      style={{ backgroundColor: uvDesc.color }}
                    />
                    <span>{Math.round(uvVal)}</span>
                    <span class="daylight-item-tag">{uvDesc.label}</span>
                  </span>
                ) : (
                  <span class="daylight-item-value">—</span>
                )
              ) : dewVal !== null && dewDesc ? (
                <span class="daylight-item-value daylight-item-value-rated">
                  <span
                    class="daylight-metric-dot"
                    style={{ backgroundColor: dewDesc.color }}
                  />
                  <span>{formatTemp(dewVal, props.units)}</span>
                  <span class="daylight-item-tag">{dewDesc.label}</span>
                </span>
              ) : (
                <span class="daylight-item-value">—</span>
              )}
            </div>
            <div class="daylight-item">
              <span class="daylight-item-label">Wind</span>
              <span class="daylight-item-value">
                {formatWind(weather.windKmh, props.units)}
              </span>
            </div>
            <div
              class={
                todayStat ? 'daylight-item' : 'daylight-item daylight-item-right'
              }
            >
              <span class="daylight-item-label">Humidity</span>
              <span class="daylight-item-value">
                {String(weather.humidity) + '%'}
              </span>
            </div>
            {todayStat ? (
              <div class="daylight-item daylight-item-right">
                <span class="daylight-item-label">{todayStat.label}</span>
                <span class="daylight-item-value">{todayStat.value}</span>
              </div>
            ) : null}
          </div>
        </div>
      </div>

      <div class="insights-card insights-celestial">
        <div class="insights-header">
          <span class="insights-title">Moon &amp; Tides</span>
        </div>
        <div class="moon-status-row">
          <svg class="moon-status-icon" viewBox="0 0 48 48" aria-hidden="true">
            <circle cx="24" cy="24" r="20" class="moon-status-disc" />
            <g transform="translate(24 24)">
              <path d={buildMoonLitPath(props.moonPhase, 20)} class="moon-status-lit" />
            </g>
          </svg>
          <div class="moon-status-copy">
            <div class="moon-status-name">{moon.name}</div>
            <div class="moon-status-detail">
              {moon.illuminationPct}% illuminated · {moon.tideLabel}
            </div>
          </div>
        </div>
        <div class="wave-height-row">
          <span>Wave height</span>
          <strong>
            {typeof weather.waveHeightM === 'number'
              ? weather.waveHeightM.toFixed(1) + ' m'
              : '—'}
          </strong>
        </div>
        <div class="tides-heading">NEXT TIDES</div>
        {tides.length > 0 ? (
          <div class="tides-list">
            {tides.map(function (tide, idx) {
              return (
                <div class="tide-row" key={tide.time + '-' + tide.type + '-' + String(idx)}>
                  <span class={tide.type === 'high' ? 'tide-type tide-high' : 'tide-type tide-low'}>
                    {tide.type === 'high' ? 'High' : 'Low'}
                  </span>
                  <span class="tide-time">{formatHourlyLabel(tide.time, props.timeFormat)}</span>
                  <span class="tide-height">{tide.heightM.toFixed(1)} m</span>
                </div>
              );
            })}
          </div>
        ) : (
          <div class="tides-unavailable">Tide forecast unavailable</div>
        )}
        <div class="tides-source">Modelled sea level and waves · metres</div>
      </div>
    </section>
  );
}
