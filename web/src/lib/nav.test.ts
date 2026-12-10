import en from '../../messages/en.json';
import zh from '../../messages/zh.json';
import { describe, expect, it } from 'vitest';
import { homeNavigation, homeNavigationFor, isActive, isImmersiveRoute } from './nav.js';

const item = (id: string) => homeNavigation.find((entry) => entry.id === id)!;

describe('homeNavigation', () => {
	it('lists Dashboard before Others and no separate statistics destinations', () => {
		expect(homeNavigation.map((entry) => [entry.id, entry.href])).toEqual([
			['dashboard', '/'],
			['others', '/others']
		]);
		expect(homeNavigationFor('admin').map((entry) => entry.id)).toEqual(['dashboard', 'others']);
	});

	it('leaves Favorites, Bookheap and search to the header', () => {
		for (const path of ['/favorites', '/bookheap', '/search']) {
			expect(homeNavigation.some((entry) => entry.href === path || entry.id === path.slice(1))).toBe(false);
		}
	});
});

describe('isActive', () => {
	it('marks Dashboard on the root path and every dashboard tab', () => {
		for (const path of ['/', '/stats/reading', '/stats/reading/', '/stats/books', '/notes']) {
			expect(isActive(item('dashboard'), path), path).toBe(true);
		}
		expect(isActive(item('dashboard'), '/books')).toBe(false);
		expect(isActive(item('dashboard'), '/notesxyz')).toBe(false);
	});

	it('marks Others on its own path and descendants', () => {
		expect(isActive(item('others'), '/others')).toBe(true);
		expect(isActive(item('others'), '/others/wordbooks')).toBe(true);
		expect(isActive(item('others'), '/others/trash')).toBe(true);
		expect(isActive(item('others'), '/otherside')).toBe(false);
	});

	it('does not imply a sidebar destination for computed or individual book pages', () => {
		for (const path of ['/books', '/books/21', '/books/21/metadata', '/books/21/edit', '/libraries', '/shelves']) {
			expect(homeNavigation.some((entry) => isActive(entry, path)), path).toBe(false);
		}
	});
});

describe('isImmersiveRoute', () => {
	it('treats only an open reader as immersive', () => {
		expect(isImmersiveRoute('/read/21/31')).toBe(true);
		expect(isImmersiveRoute('/read')).toBe(false);
		expect(isImmersiveRoute('/books/21')).toBe(false);
	});
});

describe('bh4 translations', () => {
	it('defines the same non-empty Bookheap page keys in English and Chinese', () => {
		const keys = (messages: Record<string, string>) => Object.keys(messages).filter((key) => key.startsWith('bh4.'));
		expect(keys(en).length).toBeGreaterThan(0);
		expect(keys(zh).sort()).toEqual(keys(en).sort());
		for (const key of keys(zh)) expect((zh as Record<string, string>)[key].trim()).not.toBe('');
	});
});

describe('ux1 translations', () => {
	it('defines the same non-empty shell keys in English and Chinese', () => {
		const keys = (messages: Record<string, string>) => Object.keys(messages).filter((key) => key.startsWith('ux1.'));
		expect(keys(en).length).toBeGreaterThan(0);
		expect(keys(zh).sort()).toEqual(keys(en).sort());
		for (const key of keys(zh)) expect((zh as Record<string, string>)[key].trim()).not.toBe('');
	});
});
