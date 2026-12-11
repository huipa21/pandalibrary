import en from '../../../messages/en.json';
import zh from '../../../messages/zh.json';
import { describe, expect, it } from 'vitest';
import { addableShelves, collectionTargets } from './addable.js';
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

const viewer = { id: 1, username: 'reader', display_name: 'Reader', role: 'user' };

describe('collectionTargets', () => {
	it('excludes the current collection without mutating the input', () => {
		const shelves = [shelf(7), shelf(3), shelf(9)];
		const snapshot = [...shelves];
		expect(collectionTargets(shelves, 7)).toEqual([shelf(3), shelf(9)]);
		expect(shelves).toEqual(snapshot);
		expect(collectionTargets(shelves, 100)).toEqual(snapshot);
	});
});

describe('addableShelves', () => {
	it('offers manual membership for the viewer’s collections, not inaccessible or uncollected ones', () => {
		const all = [shelf(1), shelf(2), { ...shelf(3), owner_id: 2 }, { ...shelf(4), system_key: 'unshelved' }];
		expect(addableShelves(all, viewer).map((candidate) => candidate.id)).toEqual([1, 2]);
		expect(addableShelves(all, null)).toEqual([]);
	});
});

describe('collection messages', () => {
	it('replaces shelf terminology without changing interpolation arguments', () => {
		const keys = Object.keys(en).filter((key) => key.startsWith('collections.'));
		expect(keys.length).toBeGreaterThan(5);
		for (const key of keys) expect(zh).toHaveProperty([key]);
		expect(en['shelves.title']).toBe('Collections');
		expect(zh['shelves.title']).toBe('合集');
		expect(en['bd5.remove_confirm']).toContain('{shelf}');
		// The personal shelf is a distinct catalog concept; collection copy still never says "shelf".
		// Storage-page and private-shelf quota messages legitimately name the private shelf.
		const personalShelfKey = (key: string) => key.startsWith('catalog.private_shelf.') ||
			key.startsWith('admin.storage.') || key.startsWith('settings.storage.quota_') ||
			key === 'upload.dialog.error_quota' ||
			key === 'bv6.move_to_personal' || key.startsWith('bv6.move_personal');
		expect(Object.entries(en).some(([key, value]) => !personalShelfKey(key) &&
			/\bshel(?:f|ves)\b/i.test(value.replace(/\{[^}]+\}/g, '')))).toBe(false);
		expect(Object.entries(zh).some(([key, value]) => !personalShelfKey(key) && value.includes('书架'))).toBe(false);
	});
});
