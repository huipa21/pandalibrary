import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '#lib/api/client.js';
import { getCapabilities } from './capabilities.js';

afterEach(() => vi.restoreAllMocks());

describe('getCapabilities', () => {
	it('requests the viewer capabilities endpoint and passes cancellation through', async () => {
		const capabilities = {
			can_upload_public: true,
			personal_library_id: 12,
			private_shelf_unlocked: false
		};
		const request = vi.spyOn(api, 'request').mockResolvedValue(capabilities);
		const signal = new AbortController().signal;
		await expect(getCapabilities(signal)).resolves.toBe(capabilities);
		expect(request).toHaveBeenCalledWith('/me/capabilities', { signal });
	});
});
