import { describe, expect, it } from 'vitest';
import type { BookFile } from '#lib/catalog/types.js';
import { derivePdfChapterTitles, pdfSectionsKey, titleForPage } from './pdf-sections.js';

describe('titleForPage', () => {
	const titles = new Map([
		[1, 'Front Matter'],
		[5, 'Chapter One'],
		[12, 'Chapter Two']
	]);

	it('returns the section of the exact page', () => {
		expect(titleForPage(titles, 5)).toBe('Chapter One');
		expect(titleForPage(titles, 12)).toBe('Chapter Two');
	});

	it('uses the last section that started at or before the page', () => {
		expect(titleForPage(titles, 6)).toBe('Chapter One');
		expect(titleForPage(titles, 11)).toBe('Chapter One');
		expect(titleForPage(titles, 40)).toBe('Chapter Two');
	});

	it('returns null before the first section', () => {
		expect(titleForPage(new Map([[3, 'Chapter One']]), 2)).toBeNull();
	});

	it('returns null for an empty map', () => {
		expect(titleForPage(new Map(), 1)).toBeNull();
	});

	it('finds the preceding section without depending on key order', () => {
		const unordered = new Map([
			[12, 'Chapter Two'],
			[1, 'Front Matter'],
			[5, 'Chapter One']
		]);
		expect(titleForPage(unordered, 7)).toBe('Chapter One');
		expect(titleForPage(unordered, 1)).toBe('Front Matter');
	});
});

describe('derivePdfChapterTitles', () => {
	const file = (download_url: string): BookFile => ({
		id: 71,
		format: 'pdf',
		size_bytes: 2048,
		download_url,
		original_filename: 'scan.pdf',
		created_at: '2026-01-01T00:00:00Z'
	});

	it('keys the outline cache by book, file and file version', () => {
		expect(pdfSectionsKey(1, { id: 71, size_bytes: 2048 })).toBe('1:71:2048');
		expect(pdfSectionsKey(1, { id: 71, size_bytes: 4096 })).not.toBe(pdfSectionsKey(1, { id: 71, size_bytes: 2048 }));
	});

	it('resolves to an empty map instead of throwing when the file cannot be opened', async () => {
		await expect(derivePdfChapterTitles(1, file('https://example.test/not-a-book'))).resolves.toEqual(new Map());
	});

	it('resolves to an empty map when the caller aborts before loading', async () => {
		const controller = new AbortController();
		controller.abort();
		const titles = await derivePdfChapterTitles(1, file('/api/v1/books/1/files/71?v=0'), { signal: controller.signal });
		expect(titles.size).toBe(0);
	});
});
