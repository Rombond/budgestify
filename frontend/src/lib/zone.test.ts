import { afterEach, describe, expect, it } from 'vitest';
import { monthOf } from '#lib/budget/month.js';
import { allZones, civilDate, setZone } from './zone.js';

describe('civil dates', () => {
	const evening = new Date('2026-12-01T02:30:00Z');
	afterEach(() => setZone(undefined));

	it('follow the zone that is set', () => {
		setZone('America/Toronto');
		expect(civilDate(evening)).toBe('2026-11-30');
		expect(monthOf(evening)).toBe('2026-11');
		setZone('Asia/Tokyo');
		expect(civilDate(evening)).toBe('2026-12-01');
	});

	it('ignore an unknown zone', () => {
		setZone('Mars/Olympus');
		expect(civilDate(evening)).toBe(civilDate(evening, undefined));
	});

	it('list the zone in use', () => {
		expect(allZones('UTC')).toContain('UTC');
		expect(allZones('UTC')).toContain('America/Toronto');
	});
});
