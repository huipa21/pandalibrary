import { describe, expect, it } from 'vitest';
import { collectionTargets } from './addable.js';
import type { Shelf } from './types.js';

const shelf = (id: number): Shelf => ({
	id,
	kind: 'private',
	owner_id: 1,
	name: `Shelf ${id}`,
	description: null,
	created_by: 1,
	visible_book_count: 0,
	created_at: '2026-11-03T00:00:00Z',
	updated_at: '2026-11-03T00:00:00Z'
});

describe('collectionTargets', () => {
	it('excludes the current collection without mutating the input', () => {
		const shelves = [shelf(7), shelf(3), shelf(9)];
		const snapshot = [...shelves];
		expect(collectionTargets(shelves, 7)).toEqual([shelf(3), shelf(9)]);
		expect(shelves).toEqual(snapshot);
		expect(collectionTargets(shelves, 100)).toEqual(snapshot);
	});
});
