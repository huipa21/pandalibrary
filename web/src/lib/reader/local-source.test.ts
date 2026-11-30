import { describe, expect, it } from 'vitest';
import { makeLocalSource } from './local-source.js';

describe('makeLocalSource', () => {
	it('exposes the local file name, type, and size without network access', async () => {
		const file = new File([new Uint8Array([1, 2, 3, 4, 5, 6])], 'sample.epub', { type: 'application/epub+zip' });
		const source = makeLocalSource(file, { bookId: 7, fileId: 8, bookTitle: 'Sample' });
		expect(source.name).toBe('sample.epub');
		expect(source.type).toBe('application/epub+zip');
		expect(source.size).toBe(6);
		expect(source.bookMeta).toEqual({ bookId: 7, fileId: 8, bookTitle: 'Sample' });
		expect(await source.read(1, 3)).toEqual(new Uint8Array([2, 3, 4]));
		expect(await source.read(4, 100)).toEqual(new Uint8Array([5, 6]));
		expect(await source.read(100, 10)).toEqual(new Uint8Array());
	});

	it('infers a usable type when the browser supplies none', () => {
		const source = makeLocalSource(new File([new Uint8Array([7])], 'comic.cbz'));
		expect(source.name).toBe('comic.cbz');
		expect(source.type).toBe('application/vnd.comicbook+zip');
		expect(source.size).toBe(1);
	});
});
