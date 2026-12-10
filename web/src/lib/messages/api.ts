import { api, type JsonValue } from '#lib/api/client.js';

export type MessageFilter = 'all' | 'unread' | 'read';

export interface Message {
	readonly id: number;
	readonly kind: 'system' | 'admin';
	readonly event: string;
	readonly title: string;
	readonly body: string;
	readonly sender_id: number | null;
	readonly entity_kind: 'submission' | 'book' | null;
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
	filter: MessageFilter,
	cursor?: string | null,
	limit = 30,
	signal?: AbortSignal
): Promise<MessagePage> {
	const params = new URLSearchParams({ filter, limit: String(limit) });
	if (cursor) params.set('cursor', cursor);
	return api.request<MessagePage>(`${MESSAGES}?${params.toString()}`, { signal });
}

export function unreadMessageCount(signal?: AbortSignal): Promise<{ unread: number }> {
	return api.request<{ unread: number }>(`${MESSAGES}/unread-count`, { signal });
}

export function getMessage(id: number, signal?: AbortSignal): Promise<{ message: Message }> {
	return api.request<{ message: Message }>(`${MESSAGES}/${id}`, { signal });
}

export function markMessageRead(id: number): Promise<{ message: Message }> {
	return api.request<{ message: Message }>(`${MESSAGES}/${id}/read`, { method: 'POST' });
}

export interface SendMessageInput {
	readonly all: boolean;
	readonly user_ids: number[];
	readonly title: string;
	readonly body: string;
}

export function sendMessage(input: SendMessageInput): Promise<{ id: number }> {
	return api.request<{ id: number }>('/admin/messages', {
		method: 'POST',
		body: input as unknown as { [key: string]: JsonValue }
	});
}
