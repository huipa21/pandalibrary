import { describe, expect, it } from 'vitest';
import type { NormalizedRect } from './types.js';
import { subtractRects } from './geometry.js';

const rect = (x: number, y: number, width: number, height: number): NormalizedRect => ({ x, y, width, height });

describe('subtractRects', () => {
	it('keeps every rect when the cut is on another line', () => {
		const rects = [rect(0.1, 0.1, 0.2, 0.02)];
		expect(subtractRects(rects, [rect(0.1, 0.2, 0.2, 0.02)])).toEqual(rects);
	});

	it('splits a line into left and right remainders around a middle cut', () => {
		expect(subtractRects([rect(0.1, 0.1, 0.6, 0.02)], [rect(0.3, 0.1, 0.2, 0.02)]))
			.toEqual([rect(0.1, 0.1, 0.2, 0.02), rect(0.5, 0.1, 0.2, 0.02)]);
	});

	it('keeps only the left remainder when the cut reaches the end', () => {
		expect(subtractRects([rect(0.1, 0.1, 0.6, 0.02)], [rect(0.4, 0.1, 0.5, 0.02)]))
			.toEqual([rect(0.1, 0.1, 0.3, 0.02)]);
	});

	it('returns no fragments when the cut fully covers the rect', () => {
		expect(subtractRects([rect(0.2, 0.1, 0.2, 0.02)], [rect(0.1, 0.1, 0.5, 0.02)])).toEqual([]);
	});

	it('merges overlapping cut spans before splitting', () => {
		expect(subtractRects([rect(0, 0.1, 1, 0.02)], [
			rect(0.2, 0.1, 0.2, 0.02),
			rect(0.3, 0.1, 0.2, 0.02)
		])).toEqual([rect(0, 0.1, 0.2, 0.02), rect(0.5, 0.1, 0.5, 0.02)]);
	});

	it('rounds fragments to five decimals', () => {
		const [left] = subtractRects([rect(0.1, 0.1, 0.3, 0.02)], [rect(0.123456, 0.1, 0.1, 0.02)]);
		expect(left).toEqual(rect(0.1, 0.1, 0.02346, 0.02));
	});

	it('drops fragments below the minimum width', () => {
		expect(subtractRects([rect(0.1, 0.1, 0.2, 0.02)], [rect(0.1, 0.1, 0.19995, 0.02)]))
			.toEqual([]);
	});
});
