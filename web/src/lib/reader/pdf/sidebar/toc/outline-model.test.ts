import { getDocument } from 'pdfjs-dist/legacy/build/pdf.mjs';
import type { PDFDocumentProxy } from 'pdfjs-dist';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
	currentNode,
	flattenOutline,
	isImageNameTitle,
	isImageOnlyOutline,
	loadOutline,
	outlineIndex,
	outlineTitle,
	resolveOutlineOffset,
	safeOutlineUrl,
	sectionTitleAt,
	warmOutlineIndex,
	type OutlineNode
} from './outline-model';
import { outlinePdfFixture } from './outline-fixture';
import { pdfFixture } from '../../../fixtures';

const tasks: { destroy(): Promise<void> }[] = [];

async function openPdf(data: Buffer) {
	const task = getDocument({ data: new Uint8Array(data) });
	tasks.push(task);
	return task.promise;
}

afterEach(async () => {
	await Promise.all(tasks.splice(0).map((task) => task.destroy()));
});

function node(id: string, page: number | null, offset: number, depth: number): OutlineNode {
	return { id, title: id, depth, page, offset, url: null, children: [] };
}

describe('outline model', () => {
	it('resolves pages eagerly and defers XYZ offsets until navigation', async () => {
		const pdf = await openPdf(outlinePdfFixture());
		const pageSpy = vi.spyOn(pdf, 'getPage');
		const outline = await loadOutline(pdf);

		expect(outline.map((entry) => entry.title)).toEqual(['Part One', 'Part Two', 'Unresolved', 'Project site']);
		expect(outline[0]).toMatchObject({ page: 1, offset: 0 });
		expect(outline[0].children).toMatchObject([
			{ title: 'Opening', page: 1, offset: 0 },
			{ title: 'Middle', page: 2, offset: 0 }
		]);
		expect(outline[1]).toMatchObject({ page: 3, offset: 0 });
		expect(outline[2]).toMatchObject({ page: null, offset: 0 });
		expect(outline[3]).toMatchObject({ page: null, url: 'https://example.test/contents' });
		expect(pageSpy).not.toHaveBeenCalled();

		expect(await resolveOutlineOffset(pdf, outline[0].children[1])).toBe(0.5);
		expect(pageSpy).toHaveBeenCalledTimes(1);
	});

	it('returns an empty outline and reuses the result for a document fingerprint', async () => {
		const pdf = await openPdf(pdfFixture());
		const first = await loadOutline(pdf);
		const second = await loadOutline(pdf);

		expect(first).toEqual([]);
		expect(second).toBe(first);
	});

	it('rejects an already-aborted request', async () => {
		const pdf = await openPdf(outlinePdfFixture());
		const controller = new AbortController();
		controller.abort();

		await expect(loadOutline(pdf, controller.signal)).rejects.toMatchObject({ name: 'AbortError' });
	});

	it('trims, falls back, and caps titles', () => {
		expect(outlineTitle('  Chapter 1  ')).toBe('Chapter 1');
		expect(outlineTitle('  ')).toBe('Untitled');
		expect(outlineTitle('x'.repeat(301))).toHaveLength(300);
	});

	it('recognises scanner and image filenames without hiding real chapter titles', () => {
		for (const title of [
			'image-001.jpg', 'IMG_0002.JPG', 'img20181218_20571494', 'scan0003', 'Scan 0004',
			'0005.png', 'Photo 6', 'Page 1', 'Untitled', 'C:\\scans\\scan_0007.tif', '图片 8', '扫描件009'
		]) {
			expect(isImageNameTitle(title), title).toBe(true);
		}
		for (const title of ['Part One', 'Chapter 1', 'Index', 'Project site', 'Plate 1', 'Scanning electron microscopy']) {
			expect(isImageNameTitle(title), title).toBe(false);
		}
	});

	it('skips image-name outlines before resolving any destinations', async () => {
		const getDestination = vi.fn(async () => [1]);
		const getPageIndex = vi.fn(async () => 0);
		const pdf = {
			fingerprints: ['image-name-outline'],
			numPages: 2,
			getOutline: vi.fn(async () => [
				{ title: 'Image 1', dest: [1], url: null, items: [] },
				{ title: 'Image 2', dest: [2], url: null, items: [] }
			]),
			getDestination,
			getPageIndex
		} as unknown as PDFDocumentProxy;

		expect(await loadOutline(pdf)).toEqual([]);
		expect(getDestination).not.toHaveBeenCalled();
		expect(getPageIndex).not.toHaveBeenCalled();
	});

	it('detects image-only outlines through generic container entries', () => {
		expect(isImageOnlyOutline([
			{ title: 'Scanned document', items: [
				{ title: '0001.tif', items: [] },
				{ title: '0002.tif', items: [] }
			] }
		])).toBe(true);
		expect(isImageOnlyOutline([
			{ title: 'Chapter 1', items: [{ title: 'Opening', items: [] }] },
			{ title: 'Chapter 2', items: [{ title: 'Ending', items: [] }] }
		])).toBe(false);
	});

	it('keeps only safe external URL schemes', () => {
		expect(safeOutlineUrl('https://example.test')).toBe('https://example.test');
		expect(safeOutlineUrl('mailto:reader@example.test')).toBe('mailto:reader@example.test');
		expect(safeOutlineUrl('javascript:alert(1)')).toBeNull();
		expect(safeOutlineUrl('data:text/html,unsafe')).toBeNull();
		expect(safeOutlineUrl('/relative')).toBeNull();
		expect(safeOutlineUrl('not a URL')).toBeNull();
	});

	it('chooses the latest eligible location and breaks ties by depth', () => {
		const flat = [
			node('deep-tie', 2, 0.4, 2),
			node('later-shallow', 2, 0.7, 0),
			node('start', 1, 0, 0),
			node('tie', 2, 0.4, 1),
			node('future', 3, 0, 0),
			node('unresolved', null, 0, 3)
		];

		expect(currentNode(flat, 2, 0.39)?.id).toBe('start');
		expect(currentNode(flat, 2, 0.4)?.id).toBe('deep-tie');
		expect(currentNode(flat, 2, 0.69)?.id).toBe('deep-tie');
		expect(currentNode(flat, 2, 0.7)?.id).toBe('later-shallow');
		expect(currentNode(flat, 1, 0)?.id).toBe('start');
		expect(currentNode(flat, 1, -0.01)).toBeNull();
	});

	it('flattens the tree in document order with parent relationships', () => {
		const tree = [node('one', 1, 0, 0)];
		tree[0].children.push(node('one.two', 2, 0, 1));

		expect(flattenOutline(tree).map(({ id, parentId, depth }) => ({ id, parentId, depth }))).toEqual([
			{ id: 'one', parentId: null, depth: 0 },
			{ id: 'one.two', parentId: 'one', depth: 1 }
		]);
	});

	it('resolves the section title between chapters and before the first entry', () => {
		const flat = flattenOutline([node('One', 1, 0, 0), node('Two', 3, 0, 0)]);

		expect(sectionTitleAt(flat, 1, 0)).toBe('One');
		expect(sectionTitleAt(flat, 2, 0.5)).toBe('One');
		expect(sectionTitleAt(flat, 0, 0)).toBeNull();
		expect(sectionTitleAt(null, 1, 0)).toBeNull();
		expect(sectionTitleAt([], 1, 0)).toBeNull();
	});

	it('prefers the deepest entry when several share a page', () => {
		const tree = [node('Part', 2, 0, 0)];
		tree[0].children.push(node('Section', 2, 0, 1));
		tree[0].children[0].children.push(node('Detail', 2, 0, 2));

		expect(sectionTitleAt(flattenOutline(tree), 2, 0)).toBe('Detail');
	});

	it('serves section titles from the warmed outline index', async () => {
		const pdf = await openPdf(outlinePdfFixture());
		expect(outlineIndex(pdf)).toBeNull();

		const flat = await warmOutlineIndex(pdf);
		expect(outlineIndex(pdf)).toBe(flat);
		expect(sectionTitleAt(flat, 1, 0)).toBe('Opening');
		expect(sectionTitleAt(flat, 2, 0)).toBe('Middle');
		expect(sectionTitleAt(flat, 3, 0)).toBe('Part Two');
		expect(sectionTitleAt(flat, 4, 0)).toBe('Part Two');
	});

	it('indexes an outline without entries as an empty index', async () => {
		const pdf = await openPdf(pdfFixture());

		expect(await warmOutlineIndex(pdf)).toEqual([]);
		expect(outlineIndex(pdf)).toEqual([]);
		expect(sectionTitleAt(outlineIndex(pdf), 1, 0)).toBeNull();
	});
});
