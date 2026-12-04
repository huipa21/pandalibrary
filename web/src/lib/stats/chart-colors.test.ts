import { describe, expect, it } from 'vitest';
import { rampColor, rankByActivity, rankByKey } from './chart-colors.js';

function percent(color: string): number {
	const match = /var\(--chart-accent\) (\d+)%/.exec(color);
	if (!match) throw new Error(`No mix percent in ${color}`);
	return Number(match[1]);
}

describe('chart color ramp', () => {
	it('uses the accent token for a single series', () => {
		expect(rampColor(0, 1)).toBe('var(--chart-accent)');
		expect(rampColor(0, 0)).toBe('var(--chart-accent)');
	});

	it('walks from the deepest green down to the lightest level', () => {
		expect(percent(rampColor(0, 5))).toBe(100);
		expect(percent(rampColor(4, 5))).toBe(70);
		expect(rampColor(0, 5)).toBe('color-mix(in srgb, var(--chart-accent) 100%, var(--shell-surface))');
	});

	it('decreases monotonically as ranks get lighter', () => {
		const values = Array.from({ length: 6 }, (_, rank) => percent(rampColor(rank, 6)));
		expect(values).toEqual([100, 94, 88, 82, 76, 70]);
		for (let index = 1; index < values.length; index++) {
			expect(values[index]).toBeLessThan(values[index - 1]);
		}
	});

	it('clamps out-of-range ranks instead of extrapolating the ramp', () => {
		expect(rampColor(99, 3)).toBe(rampColor(2, 3));
		expect(rampColor(-4, 3)).toBe(rampColor(0, 3));
	});

	it('treats a non-finite rank as the lightest step', () => {
		expect(percent(rampColor(Number.NaN, 5))).toBe(70);
		expect(percent(rampColor(Number.POSITIVE_INFINITY, 5))).toBe(70);
		expect(percent(rampColor(Number.NEGATIVE_INFINITY, 5))).toBe(70);
	});
});

describe('series ranks', () => {
	it('ranks data keys by value without reordering the input', () => {
		const data = [{ key: 'a', value: 2 }, { key: 'b', value: 9 }, { key: 'c', value: 5 }];
		const ranks = rankByKey(data);
		expect(ranks.get('b')).toBe(0);
		expect(ranks.get('c')).toBe(1);
		expect(ranks.get('a')).toBe(2);
		expect(data.map((datum) => datum.key)).toEqual(['a', 'b', 'c']);
	});

	it('returns an empty rank map for no data', () => {
		expect(rankByKey([]).size).toBe(0);
	});

	it('breaks value ties by input order', () => {
		const ranks = rankByKey([{ key: 'x', value: 4 }, { key: 'y', value: 4 }, { key: 'z', value: 1 }]);
		expect(ranks.get('x')).toBe(0);
		expect(ranks.get('y')).toBe(1);
		expect(ranks.get('z')).toBe(2);
	});

	it('ranks books by activity without reordering the input', () => {
		const books = [
			{ book_id: 7, active_seconds: 120 },
			{ book_id: 3, active_seconds: 300 },
			{ book_id: 5, active_seconds: 120 }
		];
		const ranks = rankByActivity(books);
		expect(ranks.get(3)).toBe(0);
		expect(ranks.get(5)).toBe(1);
		expect(ranks.get(7)).toBe(2);
		expect(books.map((book) => book.book_id)).toEqual([7, 3, 5]);
	});
});
