import { describe, expect, it } from 'vitest';
import { catalogFilterChips } from './filters.js';
import type { CatalogEntity } from './types.js';

const author: CatalogEntity = { id: 4, name: 'Umberto Eco', visible_book_count: 3 };
const seriesOption: CatalogEntity = { id: 8, name: 'Saga', visible_book_count: 2 };
const tag: CatalogEntity = { id: 9, name: 'Adventure', visible_book_count: 1 };
const empty = { authors: [author], series: [seriesOption], tags: [tag] };

describe('catalogFilterChips', () => {
	it('is empty without active filters', () => {
		expect(catalogFilterChips({ ...empty, author: '', seriesFilter: '', tag: '', statuses: [] })).toEqual([]);
	});

	it('resolves names and keeps author, series, tag order', () => {
		expect(catalogFilterChips({ ...empty, author: '4', seriesFilter: '8', tag: '9', statuses: [] })).toEqual([
			{ key: 'author_id', name: 'Umberto Eco' },
			{ key: 'series_id', name: 'Saga' },
			{ key: 'tag_id', name: 'Adventure' }
		]);
	});

	it('falls back to the raw id when the option list has not loaded', () => {
		expect(catalogFilterChips({ authors: [], series: [], tags: [], author: '42', seriesFilter: '', tag: '', statuses: [] }))
			.toEqual([{ key: 'author_id', name: '42' }]);
	});

	it('emits one chip per reading status with the remaining value', () => {
		expect(catalogFilterChips({ ...empty, author: '', seriesFilter: '', tag: '', statuses: ['reading', 'on_hold'] })).toEqual([
			{ key: 'reading_status', next: 'on_hold', status: 'reading' },
			{ key: 'reading_status', next: 'reading', status: 'on_hold' }
		]);
	});

	it('clears the whole parameter when the last status chip is removed', () => {
		expect(catalogFilterChips({ ...empty, author: '', seriesFilter: '', tag: '', statuses: ['finished'] }))
			.toEqual([{ key: 'reading_status', next: '', status: 'finished' }]);
	});
});
