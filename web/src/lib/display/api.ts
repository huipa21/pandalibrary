import { api, type JsonValue } from '#lib/api/client.js';
import { parseDisplaySettings, type DisplaySettings } from './model.js';

/** Reads the public site defaults. The response is validated before it can replace a cache. */
export async function fetchDisplaySettings(): Promise<DisplaySettings> {
	const value = await api.request<unknown>('/display', { cache: 'no-store' });
	return parseDisplaySettings(value);
}

/** Replaces the site defaults. Administrator session required by the server. */
export async function saveDisplaySettings(settings: DisplaySettings): Promise<DisplaySettings> {
	const value = await api.request<unknown, JsonValue>('/admin/display', {
		method: 'PUT',
		body: settings as unknown as JsonValue
	});
	return parseDisplaySettings(value);
}
