import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, api } from '#lib/api/client.js';
import {
	BOOKHEAP_FILES_PATH,
	PERSONAL_HEAP_API,
	PERSONAL_HEAP_FILES_PATH,
	apiErrorFromResponse,
	assignHeapItems,
	assignPersonalHeapItems,
	deletePersonalHeapItems,
	getPersonalHeapItem,
	listPersonalHeapItems,
	personalHeapThumbnailUrl,
	uploadHeapFile,
	uploadPersonalHeapFile,
	type UploadRequest
} from './api.js';
import { BOOKHEAP_CHANGED_EVENT, notifyBookheapChanged } from './events.js';

afterEach(() => vi.restoreAllMocks());

class FakeRequest implements UploadRequest {
	method = '';
	url = '';
	body: FormData | null = null;
	aborted = false;
	withCredentials = false;
	status = 0;
	statusText = '';
	responseText = '';
	headers: Record<string, string> = {};
	upload: { onprogress: ((event: ProgressEvent) => void) | null } = { onprogress: null };
	onload: (() => void) | null = null;
	onerror: (() => void) | null = null;
	onabort: (() => void) | null = null;
	ontimeout: (() => void) | null = null;

	open(method: string, url: string) {
		this.method = method;
		this.url = url;
	}
	send(body: FormData) {
		this.body = body;
	}
	abort() {
		this.aborted = true;
		this.onabort?.();
	}
	getResponseHeader(name: string) {
		return this.headers[name.toLowerCase()] ?? null;
	}
	respond(status: number, body: string, contentType = 'application/json') {
		this.status = status;
		this.statusText = 'status';
		this.responseText = body;
		this.headers['content-type'] = contentType;
		this.onload?.();
	}
}

function setup() {
	const request = new FakeRequest();
	return { request, createRequest: () => request };
}

describe('uploadHeapFile', () => {
	it('posts a multipart file only and reports progress', async () => {
		const { request, createRequest } = setup();
		const onprogress = vi.fn();
		const book = new File(['data'], 'Dune.epub');
		const pending = uploadHeapFile(book, { createRequest, onprogress });
		expect(request).toMatchObject({ method: 'POST', url: BOOKHEAP_FILES_PATH, withCredentials: true });
		expect([...request.body!.keys()]).toEqual(['file']);
		expect((request.body!.get('file') as File).name).toBe('Dune.epub');

		request.upload.onprogress?.({ loaded: 3, total: 9, lengthComputable: true } as ProgressEvent);
		request.upload.onprogress?.({ loaded: 4, total: 0, lengthComputable: false } as ProgressEvent);
		expect(onprogress.mock.calls).toEqual([[3, 9], [4, null]]);

		request.respond(201, JSON.stringify({ item: { id: 12, title: 'Dune' } }));
		await expect(pending).resolves.toMatchObject({ id: 12, title: 'Dune' });
	});

	it('maps problem responses to ApiError like the JSON client', async () => {
		const { request, createRequest } = setup();
		const pending = uploadHeapFile(new File(['x'], 'a.epub'), { createRequest });
		request.respond(409, JSON.stringify({ title: 'Duplicate', status: 409, duplicate_of_book_id: 5 }), 'application/problem+json; charset=utf-8');
		const error = await pending.catch((cause: unknown) => cause);
		expect(error).toBeInstanceOf(ApiError);
		expect(error).toMatchObject({ status: 409, problem: { duplicate_of_book_id: 5 } });
	});

	it('rejects malformed success bodies, network failures and aborts', async () => {
		let { request, createRequest } = setup();
		let pending = uploadHeapFile(new File(['x'], 'a.epub'), { createRequest });
		request.respond(201, '{}');
		await expect(pending).rejects.toMatchObject({ name: 'ApiError', status: 201 });

		({ request, createRequest } = setup());
		pending = uploadHeapFile(new File(['x'], 'a.epub'), { createRequest });
		request.onerror?.();
		await expect(pending).rejects.toBeInstanceOf(TypeError);

		({ request, createRequest } = setup());
		const controller = new AbortController();
		pending = uploadHeapFile(new File(['x'], 'a.epub'), { createRequest, signal: controller.signal });
		controller.abort();
		expect(request.aborted).toBe(true);
		await expect(pending).rejects.toMatchObject({ name: 'AbortError' });

		const create = vi.fn(createRequest);
		await expect(uploadHeapFile(new File(['x'], 'a.epub'), { createRequest: create, signal: controller.signal })).rejects.toMatchObject({ name: 'AbortError' });
		expect(create).not.toHaveBeenCalled();
	});

	it('parses only valid problem bodies', () => {
		expect(apiErrorFromResponse(500, 'Internal', 'text/plain', 'oops')).toMatchObject({ status: 500, problem: undefined, responseBody: 'oops' });
		expect(apiErrorFromResponse(413, 'Too Large', 'application/problem+json', '{bad').message).toBe('HTTP 413: invalid application/problem+json response');
		expect(apiErrorFromResponse(413, 'Too Large', 'application/problem+json', '{"title":1}').problem).toBeUndefined();
		expect(apiErrorFromResponse(415, 'Unsupported', 'application/problem+json', '{"title":"Unsupported","detail":"bad format"}').message).toBe('bad format');
	});
});

describe('assignHeapItems', () => {
	it('always assigns as public books to the chosen library and collections', async () => {
		const results = [{ id: 4, ok: true, error: null, import_job_id: 9 }];
		const request = vi.spyOn(api, 'request').mockResolvedValue({ results });
		await expect(assignHeapItems({ ids: [4], library_id: 2, shelf_ids: [6, 7] })).resolves.toBe(results);
		expect(request).toHaveBeenCalledWith('/admin/bookheap/assign', {
			method: 'POST',
			body: { ids: [4], library_id: 2, shelf_ids: [6, 7], visibility: 'public' }
		});
	});
});

describe('personal Bookheap API', () => {
	it('uploads to the personal heap endpoint', async () => {
		const { request, createRequest } = setup();
		const pending = uploadPersonalHeapFile(new File(['x'], 'mine.epub'), { createRequest });
		expect(request).toMatchObject({ method: 'POST', url: PERSONAL_HEAP_FILES_PATH, withCredentials: true });
		expect(PERSONAL_HEAP_FILES_PATH).toBe(`${PERSONAL_HEAP_API}/files`);
		expect([...request.body!.keys()]).toEqual(['file']);
		request.respond(201, JSON.stringify({ item: { id: 3 } }));
		await expect(pending).resolves.toMatchObject({ id: 3 });
	});

	it('keeps the import code when a private upload was stored but not queued', async () => {
		const { request, createRequest } = setup();
		const pending = uploadPersonalHeapFile(new File(['x'], 'mine.epub'), { createRequest });
		request.respond(201, JSON.stringify({ item: { id: 3 }, assignment_error: 'quota' }));
		await expect(pending).resolves.toMatchObject({ id: 3, assignment_error: 'quota' });
	});

	it('lists, reads, deletes and assigns through /me/private-shelf/heap', async () => {
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ items: [], next_cursor: null, total: 0 })
			.mockResolvedValueOnce({ item: { id: 3 } })
			.mockResolvedValueOnce({ results: [{ id: 3, ok: true, error: null }] })
			.mockResolvedValueOnce({ results: [{ id: 3, ok: false, error: 'quota' }] });

		await listPersonalHeapItems({ status: 'ready', limit: 25, cursor: 'next' });
		await getPersonalHeapItem(3);
		await deletePersonalHeapItems([3]);
		await expect(assignPersonalHeapItems({ ids: [3], shelf_ids: [7] })).resolves.toEqual([
			{ id: 3, ok: false, error: 'quota' }
		]);

		expect(request.mock.calls).toEqual([
			['/me/private-shelf/heap/items?status=ready&limit=25&cursor=next', { signal: undefined }],
			['/me/private-shelf/heap/items/3', { signal: undefined }],
			['/me/private-shelf/heap/items/delete', { method: 'POST', body: { ids: [3] } }],
			['/me/private-shelf/heap/assign', { method: 'POST', body: { ids: [3], shelf_ids: [7] } }]
		]);
	});

	it('builds personal cover thumbnail URLs like the public heap', () => {
		expect(personalHeapThumbnailUrl({ has_cover: true, cover_url: '/api/v1/me/private-shelf/heap/items/3/cover' })).toBe(
			'/api/v1/me/private-shelf/heap/items/3/cover?thumbnail=1'
		);
		expect(personalHeapThumbnailUrl({ has_cover: false, cover_url: '/cover' })).toBeNull();
	});
});

describe('notifyBookheapChanged', () => {
	it('dispatches the shared change event', () => {
		const target = new EventTarget();
		const listener = vi.fn();
		target.addEventListener(BOOKHEAP_CHANGED_EVENT, listener);
		notifyBookheapChanged(target);
		expect(BOOKHEAP_CHANGED_EVENT).toBe('pandalibrary-bookheap-changed');
		expect(listener).toHaveBeenCalledTimes(1);
		expect(() => notifyBookheapChanged(undefined)).not.toThrow();
	});
});
