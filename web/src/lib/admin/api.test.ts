import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError } from '#lib/api/client.js';
import {
	buildAccessPath,
	buildAdminLibrariesPath,
	buildAdminUsersPath,
	buildImportsPath,
	checkAllSources,
	checkSource,
	createUser,
	clearDictionaryCache,
	createDictionaryProvider,
	createLibrary,
	createProvider,
	deleteUser,
	deleteLibrary,
	deleteDictionaryProvider,
	deleteProvider,
	fetchMetadataSettings,
	getAdminUser,
	listDictionaryProviders,
	listAllAdminLibraries,
	listImports,
	listAdminUsers,
	listMaintenanceJobs,
	listProviders,
	problemCode,
	revokeLibraryAccess,
	revokeUserCredentials,
	resetUserPassword,
	runMaintenanceJob,
	saveMetadataSettings,
	setLibraryAccessRole,
	testDictionaryProvider,
	updateDictionaryProvider,
	updateLibrary,
	updateUser,
	updateProvider,
	uploadBook
} from './api.js';
import type { AdminUserDetail, CheckReport, ImportJob, Library, MetadataSettings, SourceCheck } from './types.js';

afterEach(() => vi.restoreAllMocks());

const library = (id: number): Library => ({
	id,
	name: `Library ${id}`,
	slug: `library-${id}`,
	created_at: '2026-11-03T00:00:00Z',
	updated_at: '2026-11-03T00:00:00Z'
}) as Library;

const job: ImportJob = {
	id: 12,
	source: 'upload',
	library_id: 1,
	user_id: 9,
	uploaded_by: 'admin',
	original_name: 'Book.epub',
	sha256: null,
	status: 'pending',
	error: null,
	book_id: null,
	book_title: null,
	book_deleted: false,
	duplicate_of_book_id: null,
	created_at: '2026-11-03T00:00:00Z',
	finished_at: null
} as ImportJob;

describe('admin paths', () => {
	it('preserves account search category and query across pages', () => {
		const params = new URLSearchParams(buildAdminUsersPath({
			q: '  A&B  ', category: 'display_name', cursor: 'next/+='
		}).split('?')[1]);
		expect(params.get('q')).toBe('A&B');
		expect(params.get('category')).toBe('display_name');
		expect(params.get('cursor')).toBe('next/+=');
		expect(buildAdminUsersPath({ q: ' ', category: 'all' })).toBe('/admin/users?limit=50');
	});
	it('builds paged paths with a bounded limit and verbatim cursor', () => {
		expect(buildAdminLibrariesPath()).toBe('/admin/libraries?limit=50');
		const cursor = 'b3BhcXVl/+==';
		const params = new URLSearchParams(buildAccessPath(3, { cursor, limit: 999 }).split('?')[1]);
		expect(buildAccessPath(3).startsWith('/admin/libraries/3/access?')).toBe(true);
		expect(params.get('cursor')).toBe(cursor);
		expect(params.get('limit')).toBe('100');
		expect(buildImportsPath({ cursor: '40' })).toBe('/imports?limit=50&cursor=40');
		expect(buildImportsPath({ cursor: '40', q: ' Dune ' })).toBe('/imports?limit=50&cursor=40&q=Dune');
	});
});

describe('library and access requests', () => {
	it('sends selected icons and explicit clears while omitting unchanged icons', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ library: library(4) });
		await createLibrary('Fiction', 'fiction', 'star');
		await updateLibrary(4, { icon: 'bookmark' });
		await updateLibrary(4, { icon: '' });
		await updateLibrary(4, { name: 'Renamed' });
		expect(request.mock.calls.map((call) => call[1]?.body)).toEqual([
			{ name: 'Fiction', slug: 'fiction', icon: 'star' },
			{ icon: 'bookmark' }, { icon: '' }, { name: 'Renamed' }
		]);
	});

	it('sends the documented methods and bodies', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ library: library(4) });
		await createLibrary('Fiction', 'fiction');
		expect(request).toHaveBeenLastCalledWith('/admin/libraries', { method: 'POST', body: { name: 'Fiction', slug: 'fiction' } });
		await updateLibrary(4, { slug: 'novels' });
		expect(request).toHaveBeenLastCalledWith('/admin/libraries/4', { method: 'PATCH', body: { slug: 'novels' } });
		request.mockResolvedValue({ deleted: true });
		await deleteLibrary(4);
		expect(request).toHaveBeenLastCalledWith('/admin/libraries/4', { method: 'DELETE' });
		request.mockResolvedValue({ role: 'owner' });
		await setLibraryAccessRole(4, 7, 'owner');
		expect(request).toHaveBeenLastCalledWith('/admin/libraries/4/access/7', { method: 'PUT', body: { role: 'owner' } });
		request.mockResolvedValue({ removed: true });
		await revokeLibraryAccess(4, 7);
		expect(request).toHaveBeenLastCalledWith('/admin/libraries/4/access/7', { method: 'DELETE' });
	});

	describe('account requests', () => {
		it('uses the UX7 endpoints and sends only the documented fields', async () => {
			const request = vi.spyOn(api, 'request').mockResolvedValue({ items: [], next_cursor: null });
			await listAdminUsers({ cursor: 'next', limit: 25 });
			expect(request.mock.calls[0][0]).toBe('/admin/users?limit=25&cursor=next');
			request.mockResolvedValue({ user: { id: 7 } });
			await createUser({ username: 'reader', displayName: 'Reader', email: 'reader@example.com', password: 'a long password', role: 'user' });
			expect(request).toHaveBeenLastCalledWith('/admin/users', {
				method: 'POST', body: { username: 'reader', display_name: 'Reader', email: 'reader@example.com', password: 'a long password', role: 'user' }
			});
			await updateUser(7, { display_name: '', disabled: false });
			expect(request).toHaveBeenLastCalledWith('/admin/users/7', { method: 'PATCH', body: { display_name: '', disabled: false } });
			request.mockResolvedValue({ reset: true });
			await resetUserPassword(7, 'replacement password');
			expect(request).toHaveBeenLastCalledWith('/admin/users/7/reset-password', { method: 'POST', body: { password: 'replacement password' } });
			request.mockResolvedValue({ revoked: true });
			await revokeUserCredentials(7);
			expect(request).toHaveBeenLastCalledWith('/admin/users/7/revoke-credentials', { method: 'POST', body: {} });
			request.mockResolvedValue({ deleted: true });
			await deleteUser(7);
			expect(request).toHaveBeenLastCalledWith('/admin/users/7', { method: 'DELETE' });
			await deleteUser(7, true);
			expect(request).toHaveBeenLastCalledWith('/admin/users/7?confirm=1', { method: 'DELETE' });
		});

		it('reads one account with its deletion warning fields', async () => {
			const detail: AdminUserDetail = {
				id: 20, username: 'alpha', display_name: 'Alpha', role: 'user', locale: 'en',
				disabled: false, must_change_password: false, created_at: '2026-11-03T00:00:00Z', updated_at: '2026-11-03T00:00:00Z',
				owned_libraries: [{ id: 3, name: 'Fiction' }], has_private_books: true
			};
			const request = vi.spyOn(api, 'request').mockResolvedValueOnce({ user: detail });
			await expect(getAdminUser(20)).resolves.toEqual(detail);
			expect(request).toHaveBeenLastCalledWith('/admin/users/20');
		});
	});

	it('follows library cursors and rejects a repeated cursor', async () => {
		const request = vi
			.spyOn(api, 'request')
			.mockResolvedValueOnce({ items: [library(1)], next_cursor: 'a' })
			.mockResolvedValueOnce({ items: [library(2)], next_cursor: null });
		const all = await listAllAdminLibraries();
		expect(all.map((item) => item.id)).toEqual([1, 2]);
		expect(request).toHaveBeenCalledTimes(2);
		expect(request.mock.calls[1][0]).toContain('cursor=a');

		request
			.mockResolvedValueOnce({ items: [library(1)], next_cursor: 'a' })
			.mockResolvedValueOnce({ items: [library(2)], next_cursor: 'a' });
		await expect(listAllAdminLibraries()).rejects.toThrow(/repeated/);
	});

	it('lists imports newest first with the server cursor', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ items: [job], next_cursor: null });
		await listImports({ cursor: '12', q: 'Dune' });
		expect(request.mock.calls[0][0]).toBe('/imports?limit=50&cursor=12&q=Dune');
	});
});

describe('uploadBook', () => {
	it('posts one file as multipart with the library ID', async () => {
		const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
			new Response(JSON.stringify({ job }), { status: 202, headers: { 'content-type': 'application/json' } })
		);
		const file = new File(['epub'], 'Book.epub', { type: 'application/epub+zip' });
		await expect(uploadBook(1, file, { fetcher })).resolves.toEqual(job);
		const [url, init] = fetcher.mock.calls[0];
		expect(url).toBe('/api/v1/uploads');
		expect(init?.method).toBe('POST');
		expect(init?.headers).toBeUndefined();
		const form = init?.body as FormData;
		expect([...form.keys()]).toEqual(['library_id', 'file', 'visibility']);
		expect(form.get('library_id')).toBe('1');
		expect(form.get('visibility')).toBe('public');
		expect((form.get('file') as File).name).toBe('Book.epub');
	});

	it('includes the selected private visibility in direct uploads', async () => {
		const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
			new Response(JSON.stringify({ job }), { status: 202 })
		);
		await uploadBook(1, new File(['x'], 'a.epub'), { fetcher, visibility: 'private' });
		expect((fetcher.mock.calls[0][1]?.body as FormData).get('visibility')).toBe('private');
	});

	it('turns problem responses into ApiError', async () => {
		const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
			new Response(JSON.stringify({ status: 413, detail: 'too large' }), {
				status: 413,
				headers: { 'content-type': 'application/problem+json' }
			})
		);
		const error = await uploadBook(1, new File(['x'], 'a.epub'), { fetcher }).catch((cause: unknown) => cause);
		expect(error).toBeInstanceOf(ApiError);
		expect((error as ApiError).status).toBe(413);
		expect((error as ApiError).problem?.detail).toBe('too large');
	});
});

describe('provider and maintenance requests', () => {
	it('omits an unchanged token and sends null to remove one', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ provider: {} });
		await updateProvider('neodb', { enabled: false });
		expect(request).toHaveBeenLastCalledWith('/admin/metadata/providers/neodb', { method: 'PATCH', body: { enabled: false } });
		await updateProvider('neodb', { api_token: null, base_url: null });
		expect(request).toHaveBeenLastCalledWith('/admin/metadata/providers/neodb', {
			method: 'PATCH',
			body: { base_url: null, api_token: null }
		});
		await updateProvider('hardcover', { api_token: 'secret' });
		expect(request.mock.lastCall?.[1]).toEqual({ method: 'PATCH', body: { api_token: 'secret' } });
	});

	it('creates and removes providers and unwraps the catalog envelope', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ provider: {} });
		await createProvider({ provider: 'douban', enabled: false, priority: 70 });
		expect(request).toHaveBeenLastCalledWith('/admin/metadata/providers', {
			method: 'POST',
			body: { provider: 'douban', enabled: false, priority: 70 }
		});
		await createProvider({ provider: 'neodb', enabled: true, api_token: 'secret' });
		expect(request.mock.lastCall?.[1]).toEqual({
			method: 'POST',
			body: { provider: 'neodb', enabled: true, api_token: 'secret' }
		});
		await deleteProvider('douban');
		expect(request).toHaveBeenLastCalledWith('/admin/metadata/providers/douban', { method: 'DELETE' });

		request.mockResolvedValueOnce({
			providers: [{ provider: 'neodb' }],
			catalog: [{ provider: 'douban', default_priority: 70 }]
		});
		await expect(listProviders()).resolves.toEqual({
			providers: [{ provider: 'neodb' }],
			catalog: [{ provider: 'douban', default_priority: 70 }]
		});
		request.mockResolvedValueOnce({ jobs: [{ name: 'backup' }] });
		await expect(listMaintenanceJobs()).resolves.toEqual([{ name: 'backup' }]);
		request.mockResolvedValueOnce({ run: { id: 'r1', status: 'accepted' } });
		await expect(runMaintenanceJob('fts-check')).resolves.toEqual({ id: 'r1', status: 'accepted' });
		expect(request).toHaveBeenLastCalledWith('/admin/maintenance/fts-check', { method: 'POST' });
	});
});

describe('metadata settings and source checks', () => {
	const settings: MetadataSettings = {
		version: 1,
		auto_complete: false,
		prefetch_cover: true,
		proxy: '',
		cover_user_agent: '',
		cover_referer: '',
		cover_hosts: {}
	};

	it('reads and replaces settings with the object itself as the PUT body', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ settings });
		await expect(fetchMetadataSettings()).resolves.toEqual(settings);
		expect(request.mock.lastCall?.[0]).toBe('/admin/metadata/settings');

		const changed = { ...settings, auto_complete: true };
		await expect(saveMetadataSettings(changed)).resolves.toEqual(settings);
		const options = request.mock.lastCall?.[1] as { method?: string; body?: unknown };
		expect(options.method).toBe('PUT');
		expect(options.body).toEqual(changed);
	});

	it('probes every source with an empty array and unwraps both envelopes', async () => {
		const request = vi.spyOn(api, 'request');
		const report: CheckReport = { providers: [], generated_at: 42, settings_hash: 'hash' };
		request.mockResolvedValueOnce({ report });
		await expect(checkAllSources([])).resolves.toEqual(report);
		expect(request.mock.lastCall?.[0]).toBe('/admin/metadata/providers/check');
		const options = request.mock.lastCall?.[1] as { method?: string; body?: unknown };
		expect(options.method).toBe('POST');
		expect(options.body).toEqual({ providers: [] });

		const check: SourceCheck = {
			provider: 'openlibrary',
			network: { ok: true, code: 'ok', rtt_ms: 3 },
			lookup: { ok: true, code: 'ok', rtt_ms: 4 },
			cover: { ok: false, code: 'cover_url_missing', rtt_ms: 5 },
			recommended: false,
			recommended_priority: 10,
			error_code: 'cover_url_missing'
		};
		request.mockResolvedValueOnce({ check });
		await expect(checkSource('openlibrary')).resolves.toEqual(check);
		expect(request).toHaveBeenLastCalledWith('/admin/metadata/providers/openlibrary/check', { method: 'POST' });
	});

	it('normalizes a missing report and exposes the problem code extension', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValueOnce({});
		await expect(checkAllSources(['openlibrary'])).resolves.toEqual({
			providers: [],
			generated_at: 0,
			settings_hash: ''
		});
		expect(request.mock.lastCall?.[1]).toMatchObject({ body: { providers: ['openlibrary'] } });

		expect(problemCode(new ApiError(502, 'Bad Gateway', '', { code: 'cover_timeout' }))).toBe('cover_timeout');
		expect(problemCode(new Error('offline'))).toBe('unknown');
	});
});

describe('dictionary provider requests', () => {
	const provider = {
		id: 1,
		kind: 'mw-collegiate',
		name: 'Merriam-Webster',
		preset: true,
		signup_url: 'https://dictionaryapi.com/register/index',
		base_url: null,
		has_api_key: true,
		enabled: true,
		verified: true,
		priority: 10,
		directions: [{ from: 'en', to: 'en', sources: ['mw-collegiate'] }],
		cached_words: 4,
		updated_at: '2026-01-01T00:00:00Z'
	};

	it('lists providers with the cache size and fills missing collections', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValueOnce({ providers: [provider], cache_entries: 42 });
		await expect(listDictionaryProviders()).resolves.toEqual({ providers: [provider], catalog: [], cache_entries: 42 });
		expect(request).toHaveBeenLastCalledWith('/admin/dictionary/providers', { signal: undefined });
		const { cached_words: _cachedWords, ...withoutCache } = provider;
		request.mockResolvedValueOnce({ providers: [{ ...withoutCache, directions: undefined }] });
		await expect(listDictionaryProviders()).resolves.toEqual({ providers: [{ ...provider, directions: [], cached_words: 0 }], catalog: [], cache_entries: 0 });
	});

	it('creates a catalog provider and omits unset optional fields', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ provider });
		await expect(createDictionaryProvider({ kind: 'mw-collegiate' })).resolves.toEqual(provider);
		expect(request).toHaveBeenLastCalledWith('/admin/dictionary/providers', {
			method: 'POST',
			body: { kind: 'mw-collegiate' }
		});
		await createDictionaryProvider({ kind: 'mw-collegiate', api_key: 'secret', priority: 5 });
		expect(request.mock.lastCall?.[1]).toEqual({
			method: 'POST',
			body: { kind: 'mw-collegiate', api_key: 'secret', priority: 5 }
		});
	});

	it('patches only provided fields and sends null to remove the key', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ provider });
		await expect(updateDictionaryProvider(1, { api_key: 'secret' })).resolves.toEqual(provider);
		expect(request).toHaveBeenLastCalledWith('/admin/dictionary/providers/1', { method: 'PATCH', body: { api_key: 'secret' } });
		await updateDictionaryProvider(1, { api_key: null, enabled: false, priority: 0 });
		expect(request.mock.lastCall?.[1]).toEqual({ method: 'PATCH', body: { api_key: null, enabled: false, priority: 0 } });
	});

	it('deletes a provider and clears the cache', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValueOnce(undefined);
		await expect(deleteDictionaryProvider(3)).resolves.toBeUndefined();
		expect(request).toHaveBeenLastCalledWith('/admin/dictionary/providers/3', { method: 'DELETE' });
		request.mockResolvedValueOnce({ deleted: 7 });
		await expect(clearDictionaryCache()).resolves.toBe(7);
		expect(request).toHaveBeenLastCalledWith('/admin/dictionary/cache', { method: 'DELETE' });
	});

	it('tests a provider, normalizes the status, and propagates problems', async () => {
		const status = { directions: [{ from: 'en', to: 'en', sources: ['mw-collegiate'] }], sources: [] };
		const request = vi.spyOn(api, 'request').mockResolvedValueOnce({ status });
		await expect(testDictionaryProvider(2)).resolves.toEqual(status);
		expect(request).toHaveBeenLastCalledWith('/admin/dictionary/providers/2/test', { method: 'POST' });
		request.mockResolvedValueOnce({ status: {} });
		await expect(testDictionaryProvider(2)).resolves.toEqual({ directions: [], sources: [] });
		request.mockRejectedValueOnce(new ApiError(409, 'Conflict', ''));
		await expect(testDictionaryProvider(2)).rejects.toMatchObject({ status: 409 });
	});
});
