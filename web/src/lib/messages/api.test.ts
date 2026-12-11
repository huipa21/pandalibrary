import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '#lib/api/client.js';
import { deleteMessages, listMessages, markMessageRead, unreadMessageCount } from './api.js';

afterEach(() => vi.restoreAllMocks());

describe('message API helpers', () => {
	it('lists messages with the default limit and appends an explicit cursor', async () => {
		const request = vi
			.spyOn(api, 'request')
			.mockResolvedValue({ items: [], next_cursor: null, unread: 0 });

		await listMessages();
		expect(request.mock.calls[0][0]).toBe('/messages?limit=30');

		await listMessages('next/+page');
		const path = request.mock.calls[1][0];
		expect(path.startsWith('/messages?')).toBe(true);
		const params = new URLSearchParams(path.split('?')[1]);
		expect(params.get('limit')).toBe('30');
		expect(params.get('cursor')).toBe('next/+page');
	});

	it('deletes the selected messages in one DELETE with a JSON id list', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue(undefined);
		await deleteMessages([1, 2]);
		expect(request.mock.calls).toEqual([
			['/messages', { method: 'DELETE', body: { ids: [1, 2] } }]
		]);
	});

	it('marks a single message read with a POST', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({});
		await markMessageRead(7);
		expect(request.mock.calls).toEqual([['/messages/7/read', { method: 'POST' }]]);
	});

	it('reads the unread counter from its own endpoint', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ unread: 3 });
		const signal = new AbortController().signal;
		expect(await unreadMessageCount(signal)).toEqual({ unread: 3 });
		expect(request.mock.calls).toEqual([['/messages/unread-count', { signal }]]);
	});
});
