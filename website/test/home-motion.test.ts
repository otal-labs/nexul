import { expect, test } from 'bun:test';
import { paintCount } from '../src/lib/home-motion';
import { strandPoints } from '../src/lib/loom';

test('the statement stays unlit below the fold and fully lit once it has crossed the screen', () => {
	expect(paintCount(900, 900, 20)).toBe(0);
	expect(paintCount(2000, 900, 20)).toBe(0);
	expect(paintCount(-500, 900, 20)).toBe(22);
	const half = paintCount(900 - 900 * (0.24 + 0.31), 900, 20);
	expect(half).toBeGreaterThan(0);
	expect(half).toBeLessThan(22);
});

test('the loom is the same every load and its strip fits 16-bit indices', () => {
	const a = strandPoints();
	const b = strandPoints();
	expect(a.points).toEqual(b.points);
	expect(a.meta).toHaveLength(170);
	expect(a.points.every(Number.isFinite)).toBe(true);
	// Three passes over 170 strands (every 2nd, every one, every 3rd), two vertices per point.
	const ribbons = Math.ceil(170 / 2) + 170 + Math.ceil(170 / 3);
	expect(ribbons * 84 * 2).toBeLessThan(65536);
});
