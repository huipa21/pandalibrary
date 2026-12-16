import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '#lib/api/client.js';
import { refreshSiteStatus, siteStatus, startSiteStatus } from './site-status.svelte.js';

/** Minimal browser surface: the store only touches visibility, focus and the two listeners. */
function stubBrowser(initial: DocumentVisibilityState = 'visible') {
	const document = new EventTarget() as EventTarget & { visibilityState: DocumentVisibilityState };
	const visibility = { state: initial };
	Object.defineProperty(document, 'visibilityState', { get: () => visibility.state });
	const window = new EventTarget();
	vi.stubGlobal('document', document);
	vi.stubGlobal('window', window);
	return { document, window, visibility };
}

function resetStore() {
	siteStatus.maintenance = { enabled: false };
	siteStatus.reachable = true;
	siteStatus.restarting = false;
	siteStatus.restartDeadline = null;
}

beforeEach(() => {
	vi.useFakeTimers();
	resetStore();
});

afterEach(() => {
	vi.useRealTimers();
	vi.restoreAllMocks();
	vi.unstubAllGlobals();
});

describe('site status store', () => {
	it('fetches once on start and again after ten seconds', async () => {
		stubBrowser();
		const request = vi.spyOn(api, 'request').mockResolvedValue({ maintenance: { enabled: false } });

		const stop = startSiteStatus();
		expect(request.mock.calls).toEqual([['/site']]);

		await vi.advanceTimersByTimeAsync(9_999);
		expect(request).toHaveBeenCalledTimes(1);

		await vi.advanceTimersByTimeAsync(1);
		expect(request).toHaveBeenCalledTimes(2);

		stop();
	});

	it('publishes the parsed maintenance state on success', async () => {
		stubBrowser();
		vi.spyOn(api, 'request').mockResolvedValue({
			maintenance: {
				enabled: true,
				reason: 'restore',
				since: '2026-01-01T00:00:00Z',
				restarts_in_seconds: 27
			}
		});

		await refreshSiteStatus();

		expect(siteStatus.maintenance).toEqual({
			enabled: true,
			reason: 'restore',
			since: '2026-01-01T00:00:00Z',
			restarts_in_seconds: 27
		});
		expect(siteStatus.reachable).toBe(true);
		expect(siteStatus.restarting).toBe(false);
	});

	it('derives the restart deadline from the polled seconds and clears it otherwise', async () => {
		stubBrowser();
		vi.setSystemTime(new Date('2026-02-01T00:00:00Z'));
		const request = vi
			.spyOn(api, 'request')
			.mockResolvedValueOnce({ maintenance: { enabled: true, restarts_in_seconds: 27 } })
			.mockResolvedValueOnce({ maintenance: { enabled: true } });

		await refreshSiteStatus();
		expect(siteStatus.restartDeadline).toBe(Date.now() + 27_000);

		await refreshSiteStatus();
		expect(siteStatus.restartDeadline).toBeNull();
		expect(request).toHaveBeenCalledTimes(2);
	});

	it('keeps the restart deadline when a poll fails', async () => {
		stubBrowser();
		vi.setSystemTime(new Date('2026-02-01T00:00:00Z'));
		vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ maintenance: { enabled: true, restarts_in_seconds: 12 } })
			.mockRejectedValueOnce(new TypeError('Failed to fetch'));

		await refreshSiteStatus();
		const deadline = siteStatus.restartDeadline;
		expect(deadline).toBe(Date.now() + 12_000);

		await refreshSiteStatus();
		expect(siteStatus.restartDeadline).toBe(deadline);
		expect(siteStatus.reachable).toBe(false);
	});

	it('keeps the last state, flags the outage and reports a restart when the site was in maintenance', async () => {
		stubBrowser();
		const request = vi
			.spyOn(api, 'request')
			.mockResolvedValueOnce({ maintenance: { enabled: true, reason: 'manual' } })
			.mockRejectedValueOnce(new TypeError('Failed to fetch'));

		await refreshSiteStatus();
		expect(siteStatus.maintenance).toEqual({ enabled: true, reason: 'manual' });

		await refreshSiteStatus();
		expect(siteStatus.maintenance).toEqual({ enabled: true, reason: 'manual' });
		expect(siteStatus.reachable).toBe(false);
		expect(siteStatus.restarting).toBe(true);
		expect(request).toHaveBeenCalledTimes(2);
	});

	it('does not claim a restart when the site was not in maintenance', async () => {
		stubBrowser();
		vi.spyOn(api, 'request').mockRejectedValue(new TypeError('Failed to fetch'));

		await refreshSiteStatus();

		expect(siteStatus.maintenance).toEqual({ enabled: false });
		expect(siteStatus.reachable).toBe(false);
		expect(siteStatus.restarting).toBe(false);
	});

	it('clears the outage and restart flag once a poll succeeds again', async () => {
		stubBrowser();
		vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ maintenance: { enabled: true } })
			.mockRejectedValueOnce(new TypeError('Failed to fetch'))
			.mockResolvedValueOnce({ maintenance: { enabled: false } });

		await refreshSiteStatus();
		await refreshSiteStatus();
		expect(siteStatus.restarting).toBe(true);

		await refreshSiteStatus();
		expect(siteStatus.maintenance).toEqual({ enabled: false });
		expect(siteStatus.reachable).toBe(true);
		expect(siteStatus.restarting).toBe(false);
	});

	it('stays silent while the tab is hidden and refreshes on focus', async () => {
		const browser = stubBrowser('hidden');
		const request = vi.spyOn(api, 'request').mockResolvedValue({ maintenance: { enabled: false } });

		const stop = startSiteStatus();
		expect(request).not.toHaveBeenCalled();

		await vi.advanceTimersByTimeAsync(30_000);
		expect(request).not.toHaveBeenCalled();

		browser.window.dispatchEvent(new Event('focus'));
		expect(request).toHaveBeenCalledTimes(1);

		stop();
	});

	it('stops polling and detaches listeners after the stop function runs', async () => {
		const browser = stubBrowser();
		const request = vi.spyOn(api, 'request').mockResolvedValue({ maintenance: { enabled: false } });

		const stop = startSiteStatus();
		expect(request).toHaveBeenCalledTimes(1);

		stop();
		stop();

		await vi.advanceTimersByTimeAsync(30_000);
		browser.document.dispatchEvent(new Event('visibilitychange'));
		browser.window.dispatchEvent(new Event('focus'));

		expect(request).toHaveBeenCalledTimes(1);
	});
});
