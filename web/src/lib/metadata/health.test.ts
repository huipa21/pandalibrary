import { describe, expect, it } from 'vitest';
import type { MetadataDraft } from './editor.js';
import { HEALTH_FIELDS, metadataHealth } from './health.js';

function draft(overrides: Partial<MetadataDraft> = {}): MetadataDraft {
	return {
		title: 'Title',
		subtitle: '',
		original_title: '',
		description: 'Description',
		language: 'en',
		publisher: 'Publisher',
		published_date: '2020-05',
		page_count: '100',
		authors: [{ name: 'Author', role: 'author' }],
		series: { name: 'Saga', index: '1', total: '3' },
		tags: ['Fantasy'],
		genres: ['Fiction'],
		moods: [],
		age_rating: '',
		content_rating: '',
		ratings: [],
		identifiers: [{ scheme: 'isbn13', value: '9780000000001' }],
		...overrides
	};
}

describe('metadata health', () => {
	it('tracks twelve key fields', () => {
		expect(HEALTH_FIELDS).toHaveLength(12);
	});

	it('reports every key field when the draft is complete', () => {
		expect(metadataHealth(draft(), true)).toEqual({ filled: 12, total: 12, missing: [] });
	});

	it('reports a missing cover separately from the draft', () => {
		expect(metadataHealth(draft(), false)).toEqual({ filled: 11, total: 12, missing: ['cover'] });
	});

	it('treats blank strings and empty collections as missing', () => {
		const health = metadataHealth(draft({
			title: '   ',
			description: '\n',
			page_count: '',
			authors: [{ name: '  ', role: 'author' }],
			series: { name: '', index: '', total: '' },
			genres: [],
			tags: [],
			identifiers: []
		}), true);
		expect(health.filled).toBe(4);
		expect(health.missing).toEqual([
			'title', 'authors', 'description', 'page_count', 'series', 'genres', 'tags', 'isbn'
		]);
	});

	it('accepts either ISBN scheme', () => {
		const health = metadataHealth(draft({ identifiers: [{ scheme: 'isbn10', value: '0000000001' }] }), true);
		expect(health.missing).not.toContain('isbn');
		expect(metadataHealth(draft({ identifiers: [{ scheme: 'isbn10', value: '  ' }] }), true).missing).toContain('isbn');
	});

	it('ignores identifiers that are not ISBNs', () => {
		expect(metadataHealth(draft({ identifiers: [{ scheme: 'asin', value: 'B07BH453KGH' }] }), true).missing).toContain('isbn');
	});
});
