/**
 * Site-wide maintenance state published by the public `GET /api/v1/site` endpoint.
 *
 * The shell polls it every ten seconds while the tab is visible. A failing request is not
 * always an error: a restart tears the connection down on purpose, so the last known
 * maintenance state is kept and `restarting` is raised instead of reporting the site as
 * broken. Toasts belong to the caller; this module only publishes state.
 *
 * The restart deadline is derived from the last successful poll, so callers can render a
 * per-second countdown instead of stepping once per ten-second refresh.
 */
import { api } from '#lib/api/client.js';

export interface MaintenanceStatus {
	enabled: boolean;
	reason?: string;
	since?: string;
	restarts_in_seconds?: number;
	message?: string;
}

interface SiteResponse {
	maintenance: MaintenanceStatus;
}

const POLL_INTERVAL_MS = 10_000;

export const siteStatus = $state<{
	maintenance: MaintenanceStatus;
	reachable: boolean;
	restarting: boolean;
	/** Epoch ms at which the scheduled restart is due; null when none is pending. */
	restartDeadline: number | null;
}>({ maintenance: { enabled: false }, reachable: true, restarting: false, restartDeadline: null });

/** Fetches the current maintenance state. Never throws; failures are reflected in the store. */
export async function refreshSiteStatus(): Promise<void> {
	try {
		const response = await api.request<SiteResponse>('/site');
		siteStatus.maintenance = response.maintenance ?? { enabled: false };
		siteStatus.reachable = true;
		siteStatus.restarting = false;
		const seconds = response.maintenance?.restarts_in_seconds;
		siteStatus.restartDeadline = typeof seconds === 'number' && seconds > 0 ? Date.now() + seconds * 1000 : null;
	} catch {
		// Keep `maintenance` and `restartDeadline` as they were: during a restart the server is
		// unreachable by design, so the banner must keep explaining the outage and the countdown
		// must keep counting down instead of flipping to an error.
		siteStatus.reachable = false;
		if (siteStatus.maintenance.enabled) siteStatus.restarting = true;
	}
}

/** Starts the initial fetch plus ten-second polling. Returns an idempotent stop function. */
export function startSiteStatus(): () => void {
	if (typeof window === 'undefined' || typeof document === 'undefined') return () => {};

	let timer: ReturnType<typeof setInterval> | null = null;

	function stopPolling() {
		if (timer !== null) clearInterval(timer);
		timer = null;
	}

	/** Poll only while the tab is visible, and refresh immediately on focus. */
	function startPolling() {
		stopPolling();
		if (document.visibilityState !== 'visible') return;
		timer = setInterval(() => {
			if (document.visibilityState === 'visible') void refreshSiteStatus();
		}, POLL_INTERVAL_MS);
	}

	if (document.visibilityState === 'visible') void refreshSiteStatus();
	startPolling();

	const onVisibility = () => {
		if (document.visibilityState === 'visible') {
			void refreshSiteStatus();
			startPolling();
		} else {
			stopPolling();
		}
	};
	const onFocus = () => void refreshSiteStatus();
	document.addEventListener('visibilitychange', onVisibility);
	window.addEventListener('focus', onFocus);

	return () => {
		stopPolling();
		document.removeEventListener('visibilitychange', onVisibility);
		window.removeEventListener('focus', onFocus);
	};
}
