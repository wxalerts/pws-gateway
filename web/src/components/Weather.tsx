import { useCallback, useState } from 'react';
import { Link } from 'react-router-dom';
import { api, errorMessage, type History, type Reading } from '../api';
import { formatField, convert, fieldMeta, unitLabel, type UnitSystem } from '../lib/units';
import { useUnits } from '../lib/UnitsContext';
import { usePoll } from '../lib/usePoll';
import { joinHistory, latestValues, pickSources, rainSince, type Sources } from '../lib/weather';
import { Alert } from './Alert';
import { Card } from './Card';
import { Chart } from './Chart';
import { Stat, StatGrid } from './Stat';

const HOUR = 3600_000;

const RANGES = [
  { label: '24 h', hours: 24 },
  { label: '7 d', hours: 7 * 24 },
  { label: '30 d', hours: 30 * 24 },
  { label: '1 y', hours: 365 * 24 },
];

const CHARTS: { title: string; fields: [string, string, boolean?][] }[] = [
  {
    title: 'Temperature and humidity',
    fields: [
      ['temp_c', '--chart-2'],
      ['humidity_pct', '--chart-1', true],
    ],
  },
  { title: 'Pressure', fields: [['pressure_station_hpa', '--chart-4']] },
  {
    title: 'Wind speed',
    fields: [
      ['wind_speed_ms', '--chart-3'],
      ['wind_gust_ms', '--chart-5'],
    ],
  },
  { title: 'Wind direction', fields: [['wind_dir_deg', '--chart-3']] },
  { title: 'Rainfall', fields: [['rain_mm', '--chart-1']] },
];

async function perStation<T>(sources: Sources, load: (key: string) => Promise<T>) {
  const keys = [...new Set(Object.values(sources.byGroup))];
  const values = await Promise.all(keys.map(load));
  return Object.fromEntries(keys.map((k, i) => [k, values[i]]));
}

function useWeather(sources: Sources, hours: number) {
  const sig = JSON.stringify(sources.byGroup);
  const current = usePoll(
    async (signal) => {
      const [readings, day] = await Promise.all([
        perStation<Reading[]>(sources, (k) =>
          api.readings(k, new Date(Date.now() - HOUR), { signal }),
        ),
        perStation<History>(sources, (k) =>
          api.history(k, new Date(Date.now() - 25 * HOUR), { signal }),
        ),
      ]);
      return { readings, day };
    },
    15_000,
    [sig],
  );
  const past = usePoll(
    (signal) =>
      perStation<History>(sources, (k) =>
        api.history(k, new Date(Date.now() - hours * HOUR), { signal }),
      ),
    5 * 60_000,
    [sig, hours],
  );
  return { current, past };
}

function chartData(rows: Reading[], fields: [string, string, boolean?][], system: UnitSystem) {
  const series = fields
    .filter(([key]) => rows.some((r) => key in r.f))
    .map(([key, colorVar, rightAxis]) => {
      const meta = fieldMeta(key);
      return {
        label: key === 'rain_mm' ? 'Rain' : meta.label,
        colorVar,
        rightAxis,
        stepped: key === 'rain_mm',
        unit: unitLabel(meta.quantity, system),
        values: rows.map((r) => (key in r.f ? convert(r.f[key], meta.quantity, system) : null)),
      };
    });
  return { times: rows.map((r) => Date.parse(r.ts) / 1000), series };
}

/** Current conditions and history, one source station per kind of reading. */
export function Weather() {
  const { system } = useUnits();
  const [rangeIdx, setRangeIdx] = useState(0);
  const range = RANGES[rangeIdx];
  const load = useCallback(async (signal: AbortSignal) => {
    const [stations, composite] = await Promise.all([
      api.stations.list({ signal }),
      api.config.composite({ signal }),
    ]);
    return pickSources(stations, composite);
  }, []);
  const picked = usePoll(load, 60_000);
  const sources = picked.data ?? { byGroup: {}, unchosen: [] };
  const { current, past } = useWeather(sources, range.hours);

  const now = Date.now();
  const latest = latestValues(sources, current.data?.readings ?? {});
  const rainHistory = current.data?.day[sources.byGroup.rain];
  const rain = [
    ['Rain, last hour', rainSince(rainHistory, now - HOUR)],
    ['Rain today', rainSince(rainHistory, new Date().setHours(0, 0, 0, 0))],
    ['Rain, last 24 h', rainSince(rainHistory, now - 24 * HOUR)],
  ] as const;
  const value = (key: string) =>
    key in latest ? formatField(key, latest[key], system) : 'No data';
  const rows = joinHistory(sources, past.data ?? {});
  const error = picked.error ?? current.error ?? past.error;

  return (
    <>
      {error && <Alert tone="bad">{errorMessage(error)}</Alert>}
      {sources.unchosen.length > 0 && (
        <Alert tone="warn" title={`Choose a station for: ${sources.unchosen.join(', ')}`}>
          More than one station reports these. <Link to="/stations">Choose which one to use</Link>.
        </Alert>
      )}
      <Card title="Current conditions" id="current">
        <StatGrid>
          <Stat label="Temperature" value={value('temp_c')} />
          <Stat label="Humidity" value={value('humidity_pct')} />
          <Stat label="Pressure (station)" value={value('pressure_station_hpa')} />
          <Stat label="Wind speed" value={value('wind_speed_ms')} />
          <Stat label="Wind gust" value={value('wind_gust_ms')} />
          <Stat label="Wind direction" value={value('wind_dir_deg')} />
          {rain.map(([label, mm]) => (
            <Stat
              key={label}
              label={label}
              value={mm === null ? 'No data' : formatField('rain_mm', mm, system)}
            />
          ))}
        </StatGrid>
      </Card>

      <div className="page-header">
        <h2>History</h2>
        <span className="spacer" />
        <div className="range-tabs" role="group" aria-label="History range">
          {RANGES.map((r, i) => (
            <button
              key={r.label}
              type="button"
              aria-pressed={i === rangeIdx}
              onClick={() => setRangeIdx(i)}
            >
              {r.label}
            </button>
          ))}
        </div>
      </div>
      {CHARTS.map((spec) => {
        const data = chartData(rows, spec.fields, system);
        if (data.series.length === 0) return null;
        return (
          <Card key={spec.title} title={spec.title} id={spec.title.replace(/\s+/g, '-')}>
            <Chart
              times={data.times}
              series={data.series}
              title={`${spec.title} over the last ${range.label}`}
            />
          </Card>
        );
      })}
      {past.data && rows.length === 0 && <p className="muted">No history recorded yet.</p>}
    </>
  );
}
