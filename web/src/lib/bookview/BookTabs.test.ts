import { describe, expect, it, vi } from 'vitest';
import { bookTabFromPath, bookTabPath, visibleBookTabs } from './BookTabs.svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({ page: { url: new URL('https://library.invalid/books/7') } }));

describe('book tab navigation', () => {
	it('exposes the annotation tab to readers and hides the removed words tab', () => {
		expect(visibleBookTabs(false)).toEqual(['details', 'files', 'activities', 'highlights']);
		expect(visibleBookTabs(false)).not.toContain('metadata');
		expect(visibleBookTabs(false)).not.toContain('words');
		expect(visibleBookTabs(true)).toEqual(['details', 'metadata', 'files', 'activities', 'highlights']);
	});

	it('preserves the Annotations tab when switching books and recognizes deep links', () => {
		expect(bookTabPath(7, bookTabFromPath('/books/4/highlights/'))).toBe('/books/7/highlights');
		expect(bookTabFromPath('/books/4/reading-log')).toBe('activities');
		expect(bookTabFromPath('/books/4/words')).toBe('details');
		expect(bookTabPath(7, 'details')).toBe('/books/7');
	});
});
