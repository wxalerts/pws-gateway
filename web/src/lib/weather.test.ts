import { describe, expect, it } from 'vitest';
import type { Station } from '../api';
import { joinHistory, pickSources, rainSince } from './weather';

const station = (key: string, fields: string[]) => ({ key, selected: true, fields }) as Station;

describe('weather', () => {
  const stations = [station('a', ['temp_c', 'rain_mm']), station('b', ['temp_c'])];

  it('takes the only station, and asks when two report and none is chosen', () => {
    expect(pickSources(stations, {})).toEqual({
      byGroup: { rain: 'a' },
      unchosen: ['Temperature'],
    });
    expect(pickSources(stations, { temperature: 'b' }).byGroup.temperature).toBe('b');
  });

  it('adds rain and leaves a gap where steps are missing', () => {
    const history = {
      step_s: 300,
      readings: [
        { ts: '2026-01-01T00:00:00Z', f: { rain_mm: 0.5 } },
        { ts: '2026-01-01T00:10:00Z', f: { rain_mm: 0.25 } },
      ],
    };
    expect(rainSince(history, Date.parse('2026-01-01T00:05:00Z'))).toBe(0.25);
    const rows = joinHistory({ byGroup: { rain: 'a' }, unchosen: [] }, { a: history });
    expect(rows.map((r) => r.f)).toEqual([{ rain_mm: 0.5 }, {}, { rain_mm: 0.25 }]);
  });
});
