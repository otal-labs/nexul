import { expect, test } from 'bun:test';
import { DROP_SECONDS, arrival } from '../src/lib/beam';

test('the beam has not fallen or spread before it starts, and both settle at 1', () => {
	expect(arrival(-1)).toEqual({ drop: 0, spread: 0 });
	expect(arrival(0)).toEqual({ drop: 0, spread: 0 });
	expect(arrival(60)).toEqual({ drop: 1, spread: 1 });
});

test('the shaft lands at speed and its light spreads at once, with no pause between', () => {
	const lastTenth = (arrival(DROP_SECONDS).drop - arrival(DROP_SECONDS - 0.1).drop) / 0.1;
	expect(lastTenth).toBeGreaterThan(1 / DROP_SECONDS);
	expect(arrival(DROP_SECONDS * 0.94).spread).toBe(0);
	const landing = arrival(DROP_SECONDS);
	expect(landing.drop).toBe(1);
	expect(landing.spread).toBeGreaterThan(0);
	expect(landing.spread).toBeLessThan(1);
});

test('the hero canvases shade fewer pixels than the screen shows', async () => {
	const { beamScale } = await import('../src/lib/beam');
	const { smokeScale } = await import('../src/lib/smoke');
	expect(beamScale(1)).toBe(0.75);
	expect(beamScale(2)).toBe(1.125);
	expect(smokeScale(1)).toBe(0.5);
	expect(smokeScale(3)).toBe(0.75);
});
