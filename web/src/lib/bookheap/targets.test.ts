import { describe, expect, it } from 'vitest';
import type { Library } from '#lib/catalog/types.js';
import type { Shelf } from '#lib/shelves/types.js';
import { assignableLibraries, writableCollections } from './targets.js';

function shelf(id: number, overrides: Partial<Shelf> = {}): Shelf {
	return {
		id,
		kind: 'private',
		owner_id: 1,
		name: `Shelf ${id}`,
		description: null,
		created_by: 1,
		visible_book_count: 0,
		created_at: '2026-01-01T00:00:00Z',
		updated_at: '2026-01-01T00:00:00Z',
		...overrides
	};
}

function library(id: number, overrides: Partial<Library> = {}): Library {
	return {
		id,
		name: `Library ${id}`,
		slug: `library-${id}`,
		visible_book_count: 0,
		created_at: '2026-01-01T00:00:00Z',
		updated_at: '2026-01-01T00:00:00Z',
		...overrides
	};
}

describe('assignableLibraries', () => {
	it('keeps only public libraries the viewer can upload to, sorted by name', () => {
		const libraries = [
			library(1, { name: 'Zebra', can_upload: true }),
			library(2, { name: 'Personal', can_upload: true, personal: true }),
			library(3, { name: 'Read only', can_upload: false }),
			library(4, { name: 'Alpha', can_upload: true })
		];
		expect(assignableLibraries(libraries).map((entry) => entry.id)).toEqual([4, 1]);
	});
});

describe('writableCollections', () => {
	it('accepts rule collections while keeping ownership and system restrictions', () => {
		const shelves = [
			shelf(1, { name: 'Zebra' }),
			shelf(2, { name: 'Alpha' }),
			shelf(3, { name: 'Theirs', owner_id: 2 }),
			shelf(4, { name: 'Smart', mode: 'automatic' }),
			shelf(5, { name: 'Unshelved', system_key: 'unshelved' }),
			shelf(6, { name: 'Favorites', system_key: 'favorites' }),
			shelf(1, { name: 'Zebra' })
		];
		expect(writableCollections(shelves, { id: 1 }).map((entry) => entry.id)).toEqual([6, 2, 4, 1]);
	});
});
