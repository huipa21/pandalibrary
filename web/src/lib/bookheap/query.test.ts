import { describe, expect, it, vi } from 'vitest';
import type { HeapListOptions, HeapPage } from './api.js';
import { EMPTY_HEAP_QUERY, fetchHeapPage, heapQueryKey, isFiltered, normalizeHeapQuery, type HeapStatusFilter } from './query.js';
import { heapItem } from './test-fixtures.js';

describe('normalizeHeapQuery', () => {
	it('trims the search text and keeps a known status', () => {
		expect(normalizeHeapQuery({ status: 'duplicate', q: '  dune  ' })).toEqual({ status: 'duplicate', q: 'dune' });
	});

	it('caps the search text at the server limit', () => {
		expect(normalizeHeapQuery({ status: '', q: 'x'.repeat(250) }).q).toHaveLength(200);
	});

	it('drops an unknown status', () => {
		expect(normalizeHeapQuery({ status: 'bogus' as HeapStatusFilter, q: 'dune' })).toEqual({ status: '', q: 'dune' });
	});

	it('leaves an empty query unchanged', () => {
		expect(normalizeHeapQuery({ status: '', q: '   ' })).toEqual(EMPTY_HEAP_QUERY);
		expect(normalizeHeapQuery(EMPTY_HEAP_QUERY)).toEqual(EMPTY_HEAP_QUERY);
	});
});

describe('heap query helpers', () => {
	it('keys queries by normalized search text and reports filtering', () => {
		expect(heapQueryKey({ status: '', q: ' x ' })).toBe(heapQueryKey({ status: '', q: 'x' }));
		expect(isFiltered({ status: '', q: '' })).toBe(false);
		expect(isFiltered({ status: 'ready', q: '' })).toBe(true);
		expect(isFiltered({ status: '', q: 'x' })).toBe(true);
	});
});

describe('fetchHeapPage', () => {
	it('passes a single status, search and cursor straight through', async () => {
		const list = vi.fn(async (): Promise<HeapPage> => ({ items: [heapItem(1)], next_cursor: 'n', total: 3 }));
		const page = await fetchHeapPage({ status: 'ready', q: ' dune ' }, 'c1', undefined, list, 10);
		expect(page.total).toBe(3);
		expect(list).toHaveBeenCalledWith({ status: 'ready', q: 'dune', cursor: 'c1', limit: 10, signal: undefined });
	});

	it('merges queued and importing pages for the combined filter until both are exhausted', async () => {
		const pages: Record<string, HeapPage> = {
			'queued:': { items: [heapItem(5, { status: 'queued' }), heapItem(3, { status: 'queued' })], next_cursor: 'q2', total: 3 },
			'importing:': { items: [heapItem(4, { status: 'importing' })], next_cursor: null, total: 1 },
			'queued:q2': { items: [heapItem(1, { status: 'queued' })], next_cursor: null, total: 3 }
		};
		const calls: string[] = [];
		const list = vi.fn(async (options: HeapListOptions) => {
			const key = `${options.status}:${options.cursor ?? ''}`;
			calls.push(key);
			return pages[key];
		});
		const first = await fetchHeapPage({ status: 'active', q: '' }, null, undefined, list, 2);
		expect(first.items.map((item) => item.id)).toEqual([5, 4, 3]);
		expect(first.total).toBe(4);
		expect(first.next_cursor).not.toBeNull();
		const second = await fetchHeapPage({ status: 'active', q: '' }, first.next_cursor, undefined, list, 2);
		expect(second.items.map((item) => item.id)).toEqual([1]);
		expect(second.next_cursor).toBeNull();
		expect(second.total).toBe(4);
		expect(calls).toEqual(['queued:', 'importing:', 'queued:q2']);
	});

	it('rejects a malformed combined cursor', async () => {
		const list = vi.fn();
		await expect(fetchHeapPage({ status: 'active', q: '' }, 'not json', undefined, list)).rejects.toThrow();
		expect(list).not.toHaveBeenCalled();
	});
});
