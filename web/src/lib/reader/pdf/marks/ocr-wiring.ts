import { ocrLanguagesFor } from '../ocr/languages.js';
import type { OcrStatus } from '../ocr/status.js';
import type { OcrEnhancer } from '../ocr/types.js';
import type { PdfReaderContext, PdfTool } from '../context.js';

export interface OcrWiring {
	/** Call whenever the Auto OCR switch or the tool changes. */
	update(auto: boolean, tool: PdfTool): void;
	/** Recognize one page on demand. */
	request(page: number): void;
	dispose(): void;
}

/** Whether a switch/tool change must re-run the page enhancers. */
export function ocrNeedsRerun(previous: { auto: boolean; tool: PdfTool }, next: { auto: boolean; tool: PdfTool }): boolean {
	if (previous.auto !== next.auto) return true;
	return next.auto && next.tool === 'select' && previous.tool !== 'select';
}

/**
 * Registers the scanned-page OCR enhancer with the engine. Auto OCR only runs in the Select tool; manual
 * requests run regardless of the tool. Turning Auto OCR off re-runs the enhancers, which aborts automatic
 * OCR work and removes automatic OCR layers.
 */
export function wireOcr(context: PdfReaderContext, onStatus: (status: OcrStatus) => void): OcrWiring {
	const engine = context.engine;
	let disposed = false;
	let state = { auto: context.ocr.auto, tool: context.tool.current };
	let release: (() => void) | undefined;
	let enhancer: (OcrEnhancer & { dispose(): Promise<void> }) | undefined;
	const pending = new Set<number>();
	// Loaded lazily so reading true-text PDFs never pulls in the OCR runtime.
	void import('../ocr/enhancer.js').then(({ createOcrEnhancer }) => {
		if (disposed) return;
		enhancer = createOcrEnhancer({
			auto: () => context.ocr.auto,
			autoActive: () => !disposed && context.tool.current === 'select',
			pageVisible: (page) => {
				if (page !== engine.state.page) return false;
				const element = engine.pageElement(page);
				if (!element) return false;
				const rect = element.getBoundingClientRect();
				const view = engine.viewport.getBoundingClientRect();
				return rect.bottom > view.top && rect.top < view.bottom && rect.right > view.left && rect.left < view.right;
			},
			languages: () => ocrLanguagesFor(context.bookLanguage),
			fingerprint: () => engine.fingerprint() || `book-file:${context.controller.file?.id ?? 'unknown'}`,
			visiblePage: () => engine.state.page,
			onStatus: (status) => { if (!disposed) onStatus(status); }
		});
		release = engine.addPageEnhancer(enhancer);
		for (const page of pending) {
			if (enhancer.request(page)) engine.rerunEnhancers(page);
		}
		pending.clear();
	}).catch((error: unknown) => console.error('Could not load scanned-page recognition', error));

	return {
		update(auto, tool) {
			const next = { auto, tool };
			const rerun = ocrNeedsRerun(state, next);
			state = next;
			if (rerun && release && !disposed) engine.rerunEnhancers();
		},
		request(page) {
			if (disposed || !Number.isSafeInteger(page) || page < 1 || page > engine.state.pageCount) return;
			const pageDiv = engine.pageElement(page);
			if (pageDiv?.querySelector('.pv-ocr-text')) return;
			if (!enhancer) { pending.add(page); return; }
			if (enhancer.request(page)) engine.rerunEnhancers(page);
		},
		dispose() {
			disposed = true;
			pending.clear();
			release?.();
			void enhancer?.dispose();
		}
	};
}
