import { activeViewer } from '#lib/sync/db.js';
import { OcrCache, type OcrCacheKey } from './cache.js';
import { needsOcr } from './detect.js';
import type { OcrLanguage } from './languages.js';
import { OcrQueue } from './queue.js';
import { renderOcrPage } from './render-page.js';
import type { OcrStatus } from './status.js';
import { buildOcrTextLayer } from './text-layer.js';
import { detectVisualBlocks } from './visual.js';
import type { OcrEnhancer, OcrPageContext } from './types.js';
import { OcrWorkers } from './worker.js';

export interface OcrEnhancerOptions {
	auto: () => boolean;
	autoActive: () => boolean;
	autoDelayMs?: number;
	pageVisible?: (page: number) => boolean;
	languages: () => readonly OcrLanguage[];
	fingerprint: () => string;
	visiblePage: () => number;
	onStatus: (status: OcrStatus) => void;
}

const AUTO_OCR_DELAY_MS = 5000;
const AUTO_OCR_POLL_MS = 250;
const AUTO_OCR_HIDDEN_POLL_MS = 1000;

function pause(ms: number, signal: AbortSignal): Promise<boolean> {
	return new Promise((resolve) => {
		if (signal.aborted) { resolve(false); return; }
		const finish = (ready: boolean) => {
			clearTimeout(timer);
			signal.removeEventListener('abort', abort);
			resolve(ready);
		};
		const abort = () => finish(false);
		const timer = setTimeout(() => finish(true), ms);
		signal.addEventListener('abort', abort, { once: true });
	});
}

/** Auto OCR waits until the page has stayed visible; scrolling away resets the dwell timer. */
async function waitForAuto(options: OcrEnhancerOptions, page: number, signal: AbortSignal): Promise<boolean> {
	const delay = options.autoDelayMs ?? AUTO_OCR_DELAY_MS;
	if (delay <= 0) return true;
	const visiblePoll = Math.min(AUTO_OCR_POLL_MS, delay);
	const hiddenPoll = Math.min(AUTO_OCR_HIDDEN_POLL_MS, delay);
	let visibleSince: number | null = null;
	while (!signal.aborted) {
		if (!options.auto() || !options.autoActive()) return false;
		const visible = options.pageVisible?.(page) ?? true;
		if (visible) {
			visibleSince ??= Date.now();
			if (Date.now() - visibleSince >= delay) return true;
		} else {
			visibleSince = null;
		}
		if (!(await pause(visible ? visiblePoll : hiddenPoll, signal))) return false;
	}
	return false;
}

async function account(): Promise<number | null> {
	try {
		return (await activeViewer())?.id ?? null;
	} catch (error) {
		console.warn('Could not read the offline account; OCR results will only be kept in memory.', error);
		return null;
	}
}

export function createOcrEnhancer(options: OcrEnhancerOptions): OcrEnhancer & { dispose(): Promise<void> } {
	const queue = new OcrQueue();
	const workers = new OcrWorkers();
	const cache = new OcrCache();
	const lifetime = new AbortController();
	const statuses = new Map<number, OcrStatus>();
	const manualPages = new Set<number>();
	const update = (page: number, status: OcrStatus) => {
		if (lifetime.signal.aborted) return;
		if (status.state === 'idle') statuses.delete(page);
		else statuses.set(page, status);
		const nearest = [...statuses].sort(([a], [b]) =>
			Math.abs(a - options.visiblePage()) - Math.abs(b - options.visiblePage()))[0];
		options.onStatus(nearest?.[1] ?? { state: 'idle' });
	};

	const enhance = async (context: OcrPageContext, immediate = false): Promise<void> => {
		if (lifetime.signal.aborted || context.signal.aborted) return;
		const signal = AbortSignal.any([context.signal, lifetime.signal]);
		const clear = () => update(context.page, { state: 'idle' });
		signal.addEventListener('abort', clear, { once: true });
		if (!needsOcr(context)) {
			manualPages.delete(context.page);
			return;
		}
		context.pageDiv.dataset.scanned = 'true';
		const manual = manualPages.has(context.page);
		if (!manual && !(options.auto() && options.autoActive())) {
			update(context.page, { state: 'available', page: context.page });
			return;
		}
		const valid = () => !signal.aborted && (manualPages.has(context.page) || (options.auto() && options.autoActive()));
		if (!manual && !immediate && !(await waitForAuto(options, context.page, signal))) {
			if (!signal.aborted) update(context.page, { state: 'available', page: context.page });
			return;
		}
		if (!valid()) { clear(); return; }
		try {
			const accountId = await account();
			if (!valid()) { clear(); return; }
			const key: OcrCacheKey = {
				accountId, fingerprint: options.fingerprint(), page: context.page, languages: [...options.languages()]
			};
			let page = await cache.get(key, signal);
			if (!valid()) { clear(); return; }
			if (!page) {
				page = await queue.enqueue(() => Math.abs(context.page - options.visiblePage()), signal, async () => {
					if (!valid()) throw new DOMException('OCR cancelled.', 'AbortError');
					const rendered = await renderOcrPage(context.pdfPage, signal);
					const result = await workers.recognize(
						rendered.image, rendered.width, rendered.height, key.languages,
						context.page, signal, (status) => update(context.page, status)
					);
					result.visual = detectVisualBlocks(rendered.pixels, rendered.width, rendered.height, result.lines);
					if (!valid() || await account() !== accountId) throw new DOMException('OCR account changed.', 'AbortError');
					signal.throwIfAborted();
					await cache.put(key, result, signal);
					return result;
				});
			}
			if (!valid() || await account() !== accountId) {
				clear();
				return;
			}
			signal.throwIfAborted();
			buildOcrTextLayer(context.overlay, page, context.page, signal);
			clear();
		} catch (error) {
			if (signal.aborted || error instanceof DOMException && error.name === 'AbortError') {
				clear();
				return;
			}
			update(context.page, {
				state: 'error', page: context.page, error,
				retry: () => {
					if (!valid()) return;
					clear();
					void enhance(context, true);
				}
			});
		}
	};
	return Object.assign(enhance, {
		request(page: number): boolean {
			if (lifetime.signal.aborted || !Number.isSafeInteger(page) || page < 1 || manualPages.has(page)) return false;
			manualPages.add(page);
			return true;
		},
		async dispose() {
			manualPages.clear();
			lifetime.abort();
			queue.dispose();
			cache.dispose();
			await workers.dispose();
			options.onStatus({ state: 'idle' });
		}
	});
}
