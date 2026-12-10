import type { BookFile } from '#lib/catalog/types.js';
import { validatedBookFileUrl } from '#lib/reader/api.js';
import { flattenOutline, loadOutline, OUTLINE_UNTITLED } from '#lib/reader/pdf/sidebar/toc/outline-model.js';
import { HttpRangeSource, RANGE_CHUNK_SIZE } from '#lib/reader/source.js';

/** Section title per 1-based PDF page, as resolved from the document outline. */
export type SectionTitles = ReadonlyMap<number, string>;

export interface DeriveSectionTitlesOptions {
	signal?: AbortSignal;
}

type PdfjsModule = typeof import('pdfjs-dist/legacy/build/pdf.mjs');
type PdfDocument = Awaited<ReturnType<PdfjsModule['getDocument']>['promise']>;

const sectionCache = new Map<string, Promise<Map<number, string>>>();

/** Cache identity of a file: a new upload changes the size and invalidates the outline. */
export function pdfSectionsKey(bookId: number, file: Pick<BookFile, 'id' | 'size_bytes'>): string {
	return `${bookId}:${file.id}:${file.size_bytes}`;
}

/** Sorted page keys per map, rebuilt if the map grows, so `titleForPage` stays cheap in derivations. */
const sortedPages = new WeakMap<SectionTitles, { size: number; keys: readonly number[] }>();

function pageKeys(titles: SectionTitles): readonly number[] {
	const cached = sortedPages.get(titles);
	if (cached && cached.size === titles.size) return cached.keys;
	const keys = [...titles.keys()].toSorted((a, b) => a - b);
	sortedPages.set(titles, { size: titles.size, keys });
	return keys;
}

/**
 * Chapter title for the page: the outline entry of the greatest page at or before
 * it, so a highlight inside a chapter picks up that chapter's heading.
 */
export function titleForPage(titles: SectionTitles, page: number): string | null {
	const keys = pageKeys(titles);
	let low = 0;
	let high = keys.length - 1;
	let best: number | null = null;
	while (low <= high) {
		const middle = (low + high) >> 1;
		if (keys[middle] <= page) {
			best = keys[middle];
			low = middle + 1;
		} else {
			high = middle - 1;
		}
	}
	return best === null ? null : titles.get(best) ?? null;
}

/**
 * Outline section titles for a PDF file, cached per file version and shared by
 * every caller. Never rejects: an invalid URL, a failed download, a broken PDF or
 * a document without an outline all resolve to an empty map.
 */
export async function derivePdfChapterTitles(
	bookId: number,
	file: BookFile,
	options: DeriveSectionTitlesOptions = {}
): Promise<Map<number, string>> {
	if (options.signal?.aborted) return new Map();
	const key = pdfSectionsKey(bookId, file);
	let pending = sectionCache.get(key);
	if (!pending) {
		pending = loadSectionTitles(bookId, file);
		sectionCache.set(key, pending);
		pending.catch(() => {
			if (sectionCache.get(key) === pending) sectionCache.delete(key);
		});
	}
	try {
		return await waitForAbort(pending, options.signal);
	} catch {
		return new Map();
	}
}

async function loadSectionTitles(bookId: number, file: BookFile): Promise<Map<number, string>> {
	const url = validatedBookFileUrl(bookId, file, globalThis.location?.origin ?? 'http://localhost');
	const pdfjs: PdfjsModule = await import('pdfjs-dist/legacy/build/pdf.mjs');
	const worker = await import('pdfjs-dist/legacy/build/pdf.worker.min.mjs?url');
	pdfjs.GlobalWorkerOptions.workerSrc = worker.default;
	// No persisted RangeCache and no prefetch: this reader only needs the outline.
	const source = new HttpRangeSource(url, file, fetch, null, { bookId, fileId: file.id });
	const { promise: failure, reject: rejectFailure } = Promise.withResolvers<never>();

	class OutlineRangeTransport extends pdfjs.PDFDataRangeTransport {
		private stopped = false;

		constructor() {
			super(source.size, null, true, source.name);
		}

		requestDataRange(begin: number, end: number): void {
			void source.read(begin, end - begin).then((chunk) => {
				if (!this.stopped) this.onDataRange(begin, chunk);
			}, (error) => {
				if (this.stopped) return;
				this.stopped = true;
				rejectFailure(error);
				this.onDataRange(begin, new Uint8Array(0));
			});
		}

		abort(): void {
			this.stopped = true;
			source.close();
		}
	}

	let loadingTask: ReturnType<PdfjsModule['getDocument']> | null = null;
	try {
		loadingTask = pdfjs.getDocument({
			range: new OutlineRangeTransport(),
			rangeChunkSize: RANGE_CHUNK_SIZE,
			disableAutoFetch: true,
			useWorkerFetch: false,
			verbosity: pdfjs.VerbosityLevel.ERRORS,
			enableXfa: false
		});
		const pdf: PdfDocument = await Promise.race([loadingTask.promise, failure]);
		return await pageSectionTitles(pdf);
	} finally {
		await loadingTask?.destroy().catch(() => {});
		source.close();
	}
}

/**
 * The deepest outline entry landing on a page names its section. This mirrors the
 * reader's creation-time resolution (`sectionTitleAt` -> `currentNode`), which also
 * prefers the deepest entry when several share a page, so a mark stored without a
 * chapter groups with marks created today.
 */
async function pageSectionTitles(pdf: PdfDocument): Promise<Map<number, string>> {
	const titles = new Map<number, string>();
	const depths = new Map<number, number>();
	for (const node of flattenOutline(await loadOutline(pdf))) {
		if (node.page === null || !node.title || node.title === OUTLINE_UNTITLED) continue;
		const depth = depths.get(node.page);
		if (depth !== undefined && depth >= node.depth) continue;
		depths.set(node.page, node.depth);
		titles.set(node.page, node.title);
	}
	return titles;
}

function waitForAbort<T>(promise: Promise<T>, signal?: AbortSignal): Promise<T> {
	if (!signal) return promise;
	if (signal.aborted) return Promise.reject(aborted());
	return new Promise<T>((resolve, reject) => {
		const onAbort = () => {
			signal.removeEventListener('abort', onAbort);
			reject(aborted());
		};
		signal.addEventListener('abort', onAbort, { once: true });
		promise.then(
			(value) => {
				signal.removeEventListener('abort', onAbort);
				resolve(value);
			},
			(error: unknown) => {
				signal.removeEventListener('abort', onAbort);
				reject(error);
			}
		);
	});
}

function aborted(): DOMException {
	return new DOMException('The operation was aborted.', 'AbortError');
}
