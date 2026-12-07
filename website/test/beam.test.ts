import { expect, test } from 'bun:test';
import { DROP_SECONDS, arrival } from '../src/lib/beam';

test('the beam has not fallen or spread before it starts, and both settle at 1', () => {
	expect(arrival(-1)).toEqual({ drop: 0, spread: 0 });
	expect(arrival(0)).toEqual({ drop: 0, spread: 0 });
	expect(arrival(60)).toEqual({ drop: 1, spread: 1 });
});

test('its light only runs along the frame once the shaft has nearly landed', () => {
	expect(arrival(DROP_SECONDS * 0.79).spread).toBe(0);
	const landing = arrival(DROP_SECONDS);
	expect(landing.drop).toBe(1);
	expect(landing.spread).toBeGreaterThan(0);
	expect(landing.spread).toBeLessThan(1);
});
