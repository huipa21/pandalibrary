import { IDBFactory } from 'fake-indexeddb';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const fetchMock = vi.hoisted(() => {
	const mock = vi.fn<typeof fetch>();
	globalThis.fetch = mock;
	return mock;
});

import { sha256 } from '#lib/reader/hash.js';
import { bindLocalBook, resolveLocalFile } from './open.js';
import { getLocalBinding, listLocalBindings } from './bindings.js';
import { resetLocalBooksDatabaseForTests } from './idb.js';
import { enqueueLocalWrite, flushLocalQueue, listLocalQueue } from './queue.js';
import { localFileFor, rememberLocalFile } from './session.js';
import type { BookByHashResponse, BookMatchResult } from './api.js';

const json = (body: unknown, status = 200) =>
	new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } });

const file = (name = 'Piranesi.epub', body = 'local book bytes') =>
	new File([new TextEncoder().encode(body)], name, { type: 'application/epub+zip' });

const lookup: BookByHashResponse = {
	book_id: 41,
	book_file_id: 52,
	title: 'Piranesi',
	authors: ['Susanna Clarke'],
	format: 'epub',
	library_id: 7,
	cover_url: '/api/v1/books/41/cover',
	visibility_check_passed: true,
	progress: {
		book_id: 41,
		book_file_id: 52,
		percentage: 0.36,
		locator: { type: 'cfi', value: 'epubcfi(/6/8)' },
		device: 'PandaLibrary Web',
		device_id: 'device-a',
		updated_at: '2026-01-01T00:00:00Z',
		rev: 9
	}
};

beforeEach(() => {
	resetLocalBooksDatabaseForTests();
	vi.stubGlobal('indexedDB', new IDBFactory());
	vi.stubGlobal('navigator', { onLine: true });
	fetchMock.mockReset();
});

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('local file resolution', () => {
	it('binds a by-hash hit, stores the picked file, and builds a reader route with progress', async () => {
		const picked = file();
		const digest = await sha256(picked);
		fetchMock.mockResolvedValueOnce(json(lookup));

		const result = await resolveLocalFile(picked, 3);

		expect(fetchMock.mock.calls[0]?.[0]).toBe(`/api/v1/books/by-hash/${digest}`);
		expect(result.kind).toBe('opened');
		if (result.kind !== 'opened') return;
		expect(result.response.progress?.percentage).toBe(0.36);
		expect(result.route).toBe(`/read/41/52?local=${digest}&fraction=0.36`);
		expect(localFileFor(digest)).toBe(picked);
		expect(await getLocalBinding(3, digest)).toMatchObject({
			book_id: 41, book_file_id: 52, filename: 'Piranesi.epub', format: 'epub'
		});
	});

	it('returns a fuzzy-match request when the hash is unknown', async () => {
		const picked = file('The_Left_Hand.of_Darkness.epub');
		const digest = await sha256(picked);
		fetchMock.mockResolvedValueOnce(json({ type: 'about:blank', status: 404 }, 404));

		const result = await resolveLocalFile(picked, 3);

		expect(result).toEqual({
			kind: 'match', sha256: digest, filename: picked.name, query: 'The Left Hand of Darkness'
		});
		expect(await getLocalBinding(3, digest)).toBeNull();
	});

	it('confirms a match picker result by binding and opening it', async () => {
		const picked = file('renamed.epub');
		const match: BookMatchResult = {
			book_id: 90, title: 'Piranesi', authors: ['Susanna Clarke'], cover_url: null,
			format: 'epub', library: { id: 7, name: 'Main', personal: false }
		};
		const digest = await sha256(picked);

		const opened = await bindLocalBook(3, digest, picked, { ...match, book_file_id: 91 });

		expect(opened.kind).toBe('opened');
		expect(opened.route).toBe(`/read/90/91?local=${digest}`);
		expect(localFileFor(digest)).toBe(picked);
		expect(await listLocalBindings(3)).toHaveLength(1);
		expect(await getLocalBinding(3, digest)).toMatchObject({ book_id: 90, book_file_id: 91, filename: 'renamed.epub' });
	});

	it('uses a prior binding when offline', async () => {
		const picked = file();
		const digest = await sha256(picked);
		rememberLocalFile(digest, picked);
		await bindLocalBook(3, digest, picked, { book_id: 41, book_file_id: 52, format: 'epub' });
		vi.stubGlobal('navigator', { onLine: false });

		const opened = await resolveLocalFile(picked, 3);

		expect(opened.kind).toBe('opened');
		if (opened.kind === 'opened') expect(opened.route).toBe(`/read/41/52?local=${digest}`);
		expect(fetchMock).not.toHaveBeenCalled();
	});
});

describe('local write queue', () => {
	it('buffers while offline and flushes once online', async () => {
		vi.stubGlobal('navigator', { onLine: false });
		await enqueueLocalWrite('progress', {
			book_id: 41, book_file_id: 52, percentage: 0.5, locator: null,
			device: 'PandaLibrary Web', device_id: 'device-a', updated_at: 1000, rev: 0
		});
		expect(await listLocalQueue()).toHaveLength(1);
		const send = vi.fn(async () => {});
		expect(await flushLocalQueue(send)).toBe(0);
		expect(send).not.toHaveBeenCalled();

		vi.stubGlobal('navigator', { onLine: true });
		expect(await flushLocalQueue(send)).toBe(1);
		expect(send).toHaveBeenCalledWith(expect.objectContaining({
			op: 'progress',
			payload: expect.objectContaining({ updated_at: 1000, percentage: 0.5 })
		}));
		expect(await listLocalQueue()).toEqual([]);
	});

	it('keeps failed writes and later entries for retry', async () => {
		await enqueueLocalWrite('progress', { book_id: 1, updated_at: 1 });
		await enqueueLocalWrite('highlight', { id: 'h1' });
		const send = vi.fn(async () => { throw new Error('offline'); });
		expect(await flushLocalQueue(send)).toBe(0);
		expect(await listLocalQueue()).toHaveLength(2);
	});
});
