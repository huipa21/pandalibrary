import { buildFlowLayout, registerFlowLayout } from './layout.js';
import type { OcrPage } from './types.js';
import { joinOcrWords } from './words.js';

export { joinOcrWords } from './words.js';

export function buildOcrTextLayer(overlay: HTMLElement, page: OcrPage, pageNumber = 0, signal?: AbortSignal): () => void {
	signal?.throwIfAborted();
	const layout = buildFlowLayout(page, pageNumber);
	const layer = document.createElement('div');
	layer.className = 'pv-ocr-text textLayer reader-pdf-text';
	Object.assign(layer.style, { position: 'absolute', inset: '0', overflow: 'hidden', pointerEvents: 'auto', userSelect: layout.fallback ? 'text' : 'none', lineHeight: '1' });
	layer.dataset.flow = layout.fallback ? 'fallback' : 'ready';
	registerFlowLayout(layer, layout);
	const spans = page.lines.map((line) => {
		const span = document.createElement('span');
		span.textContent = (line.words.length ? joinOcrWords(line.words) : line.text) + '\n';
		span.style.userSelect = layout.fallback ? 'text' : 'none';
		Object.assign(span.style, {
			position: 'absolute', color: 'transparent', whiteSpace: 'pre', cursor: 'text',
			left: `${line.box.x * 100}%`, top: `${line.box.y * 100}%`,
			width: `${line.box.width * 100}%`, height: `${line.box.height * 100}%`,
			transformOrigin: '0 0', fontFamily: 'sans-serif'
		});
		layer.append(span);
		return span;
	});
	overlay.append(layer);
	const measure = document.createElement('canvas').getContext('2d');
	if (!measure) {
		layer.remove();
		throw new Error('OCR text measurement is unavailable.');
	}
	function resize() {
		for (const [index, span] of spans.entries()) {
			const line = page.lines[index];
			const size = line.box.height * overlay.clientHeight;
			span.style.fontSize = `${size}px`;
			measure!.font = `${size}px sans-serif`;
			const width = measure!.measureText(span.textContent?.trimEnd() ?? '').width;
			span.style.transform = `scaleX(${width > 0 ? line.box.width * overlay.clientWidth / width : 1})`;
			// Width is the pre-transform box; its transformed width is the line box.
			if (width > 0 && overlay.clientWidth) span.style.width = `${width / overlay.clientWidth * 100}%`;
		}
	}
	const observer = new ResizeObserver(resize);
	observer.observe(overlay);
	resize();
	const cleanup = () => {
		observer.disconnect();
		layer.remove();
		signal?.removeEventListener('abort', cleanup);
	};
	signal?.addEventListener('abort', cleanup, { once: true });
	return cleanup;
}
