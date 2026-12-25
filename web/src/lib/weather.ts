// Picks which station supplies each reading on the dashboard and joins their
// histories. The rule matches the combined record the gateway uploads.

import type { History, Reading, Station } from '../api';
import { candidates, FIELD_GROUPS, type Composite } from '../components/GroupSources';

export const WEATHER_GROUPS = FIELD_GROUPS.filter((g) =>
  ['temperature', 'humidity', 'pressure', 'wind', 'rain'].includes(g.id),
);

export interface Sources {
  /** Group id to the key of the station that supplies it. */
  byGroup: Record<string, string>;
  /** Labels of groups with several stations and no choice made. */
  unchosen: string[];
}

export function pickSources(stations: Station[], composite: Composite): Sources {
  const byGroup: Record<string, string> = {};
  const unchosen: string[] = [];
  for (const g of WEATHER_GROUPS) {
    const options = candidates(stations, g.fields);
    const chosen = options.find((s) => s.key === composite[g.id]);
    if (chosen) byGroup[g.id] = chosen.key;
    else if (options.length === 1) byGroup[g.id] = options[0].key;
    else if (options.length > 1) unchosen.push(g.label);
  }
  return { byGroup, unchosen };
}

/** The newest value of each field, each taken from its group's station. */
export function latestValues(
  sources: Sources,
  readings: Record<string, Reading[]>,
): Record<string, number> {
  const out: Record<string, number> = {};
  for (const g of WEATHER_GROUPS) {
    const rows = readings[sources.byGroup[g.id]] ?? [];
    for (const field of g.fields) {
      for (let i = rows.length - 1; i >= 0; i--) {
        if (field in rows[i].f) {
          out[field] = rows[i].f[field];
          break;
        }
      }
    }
  }
  return out;
}

/** Rain counted since `sinceMs`, or null when there is no rain history. */
export function rainSince(history: History | undefined, sinceMs: number): number | null {
  const rows = history?.readings.filter((r) => 'rain_mm' in r.f) ?? [];
  if (rows.length === 0) return null;
  return rows.reduce((sum, r) => (Date.parse(r.ts) >= sinceMs ? sum + r.f.rain_mm : sum), 0);
}

/**
 * One row per step from the first point to the last. Steps with no data stay
 * empty so that an outage shows as a gap instead of a straight line.
 */
export function joinHistory(sources: Sources, histories: Record<string, History>): Reading[] {
  const rows = new Map<number, Record<string, number>>();
  let step = 0;
  for (const g of WEATHER_GROUPS) {
    const history = histories[sources.byGroup[g.id]];
    if (!history) continue;
    step = history.step_s * 1000;
    for (const r of history.readings) {
      const t = Date.parse(r.ts);
      const row = rows.get(t) ?? {};
      for (const field of g.fields) if (field in r.f) row[field] = r.f[field];
      rows.set(t, row);
    }
  }
  if (rows.size === 0) return [];
  const times = [...rows.keys()].sort((a, b) => a - b);
  const out: Reading[] = [];
  for (let t = times[0]; t <= times[times.length - 1]; t += step) {
    out.push({ ts: new Date(t).toISOString(), f: rows.get(t) ?? {} });
  }
  return out;
}
