import { api } from '#lib/api/client.js';

export interface Message {
	readonly id: number;
	readonly title: string;
	readonly body: string;
	readonly entity_kind: 'submission' | 'book' | 'import' | null;
	readonly entity_id: number | null;
	readonly created_at: string;
	readonly read_at: string | null;
}

export interface MessagePage {
	readonly items: Message[];
	readonly next_cursor: string | null;
	readonly unread: number;
}

const MESSAGES = '/messages';

export function listMessages(
	cursor?: string | null,
	limit = 30,
	signal?: AbortSignal
): Promise<MessagePage> {
	const params = new URLSearchParams({ limit: String(limit) });
	if (cursor) params.set('cursor', cursor);
	return api.request<MessagePage>(`${MESSAGES}?${params.toString()}`, { signal });
}

export function unreadMessageCount(signal?: AbortSignal): Promise<{ unread: number }> {
	return api.request<{ unread: number }>(`${MESSAGES}/unread-count`, { signal });
}

export function markMessageRead(id: number): Promise<{ message: Message }> {
	return api.request<{ message: Message }>(`${MESSAGES}/${id}/read`, { method: 'POST' });
}

export function deleteMessages(ids: number[]): Promise<void> {
	return api.request<void>(MESSAGES, { method: 'DELETE', body: { ids } });
}
