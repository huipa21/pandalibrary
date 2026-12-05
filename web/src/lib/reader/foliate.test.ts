import { afterEach, describe, expect, it, vi } from 'vitest';
import * as CFI from 'foliate-js/epubcfi.js';
import { BACKGROUNDS, withBackground } from './appearance.js';
import { READER_CONTENT_POINTER_EVENT } from './content-pointer.js';
import { FoliateReader, foliateStyles } from './foliate.js';
import { DEFAULT_SETTINGS } from './settings.js';
import type { ReaderAnnotation, ReaderEvents } from './types.js';

const engine = vi.hoisted(() => ({
	view: null as MockView | null,
	highlight: vi.fn(),
	underline: vi.fn(),
	strikethrough: vi.fn(),
	outline: vi.fn()
}));

class MockView extends EventTarget {
	style = {};
	shadowRoot = new EventTarget();
	renderer = { shadowRoot: new EventTarget() };
	isFixedLayout = false;
	open = vi.fn(async () => {});
	close = vi.fn();
	remove = vi.fn();
	clearSearch = vi.fn();
	getCFI = vi.fn((_index: number, _range?: Range) => 'epubcfi(/6/2!/4/2)');
	resolveNavigation = vi.fn((_target?: string): { index: number; anchor?: (doc: unknown) => unknown } => ({ index: 0 }));
	addAnnotation = vi.fn(async (annotation: unknown) => {
		this.dispatchEvent(new CustomEvent('draw-annotation', { detail: { annotation, draw: this.draw } }));
	});
	deleteAnnotation = vi.fn(async () => {});
	draw = vi.fn((shape, options) => shape([], options));
}

vi.mock('foliate-js/view.js', () => ({
	makeBook: async () => ({ sections: [{}] }),
	View: class extends MockView {
		constructor() {
			super();
			engine.view = this;
		}
	}
}));
vi.mock('foliate-js/overlayer.js', () => ({
	Overlayer: {
		highlight: engine.highlight, underline: engine.underline,
		strikethrough: engine.strikethrough, outline: engine.outline
	}
}));
vi.mock('./safe-content.js', () => ({
	captureBookBlobs: async (load: () => unknown) => ({ value: await load(), blobs: new Map() }),
	isolateBookSections: vi.fn()
}));

function rectangle(left: number, top: number, width: number, height: number) {
	return { left, top, right: left + width, bottom: top + height, width, height };
}

class SvgStyle {
	values: Record<string, string> = {};
	setProperty(name: string, value: string) { this.values[name] = value; }
}

class Svg {
	style = new SvgStyle();
	listeners = new Map<string, (event: Event) => void>();
	attributes: Record<string, string> = {};
	children: Svg[] = [];
	ownerDocument = svgDocument;
	constructor(readonly tag: string) {}
	setAttribute(key: string, value: string) { this.attributes[key] = value; }
	append(...elements: Svg[]) { this.children.push(...elements); }
	addEventListener(name: string, listener: (event: Event) => void) { this.listeners.set(name, listener); }
}

const svgDocument = { createElementNS: (_namespace: string, tag: string): Svg => new Svg(tag) };

class BookDocument extends EventTarget {
	documentElement = { style: { outline: '', outlineOffset: '' } };
	defaultView = Object.assign(new EventTarget(), { frameElement: null as unknown });
	rect = rectangle(10, 20, 50, 12);
	selection = {
		isCollapsed: false,
		rangeCount: 1,
		toString: () => 'Selected text',
		getRangeAt: vi.fn(() => ({
			startContainer: { nodeType: 3 }, endContainer: { nodeType: 3 },
			getBoundingClientRect: () => this.rect
		})),
		removeAllRanges: vi.fn(() => { this.selection.isCollapsed = true; })
	};
	getSelection = () => this.selection;
}

function frame(ownerDocument: BookDocument, rect = rectangle(100, 200, 400, 200)) {
	const root = Object.assign(new EventTarget(), {
		host: { getRootNode: () => ownerDocument }
	});
	return {
		ownerDocument, isConnected: true, offsetWidth: 200, offsetHeight: 100,
		clientLeft: 2, clientTop: 3, getBoundingClientRect: () => rect,
		root, getRootNode: () => root
	};
}

const readers: FoliateReader[] = [];

async function openEngine(format: 'epub' | 'cbz' = 'epub') {
	const outer = new BookDocument();
	const doc = new BookDocument();
	const iframe = frame(outer);
	doc.defaultView.frameElement = iframe;
	const events: ReaderEvents = {
		relocate: vi.fn(), selection: vi.fn(), activity: vi.fn(), keyboard: vi.fn(), error: vi.fn()
	};
	const reader = new FoliateReader({
		ownerDocument: outer, replaceChildren: vi.fn()
	} as unknown as HTMLElement, format, events);
	readers.push(reader);
	await reader.open(new Blob(['book']));
	const view = engine.view!;
	view.isFixedLayout = format === 'cbz';
	view.dispatchEvent(new CustomEvent('load', { detail: { doc, index: 0 } }));
	return { reader, view, doc, outer, iframe, events };
}

afterEach(async () => {
	await Promise.all(readers.splice(0).map((reader) => reader.destroy()));
	vi.clearAllMocks();
});

describe('Foliate page turns', () => {
	it('runs a turn that arrives mid-settle after the previous one finishes', async () => {
		const { reader, view } = await openEngine();
		const order: string[] = [];
		let release: (() => void) | undefined;
		Object.assign(view, {
			next: async () => { order.push('next:start'); await new Promise<void>((resolve) => { release = resolve; }); order.push('next:end'); },
			prev: async () => { order.push('prev'); }
		});

		const first = reader.next();
		const second = reader.previous();
		await Promise.resolve();
		expect(order).toEqual(['next:start']);
		release?.();
		await Promise.all([first, second]);
		expect(order).toEqual(['next:start', 'next:end', 'prev']);
	});
});

describe('Foliate content pointer bridge', () => {
	it('reports pointerdown inside the book frame to the embedding window', async () => {
		const { doc, outer } = await openEngine();
		const report = vi.fn();
		outer.defaultView.addEventListener(READER_CONTENT_POINTER_EVENT, report);
		doc.dispatchEvent(new Event('pointerdown'));
		expect(report).toHaveBeenCalledTimes(1);
		outer.defaultView.removeEventListener(READER_CONTENT_POINTER_EVENT, report);
	});
});

describe('Foliate insertion anchors', () => {
	it('places fixed-layout inserts by section CFI without resolving a text anchor', async () => {
		const { reader, view, doc } = await openEngine('cbz');
		Object.assign(doc.defaultView, { innerWidth: 200, innerHeight: 100 });
		Object.assign(doc, { createRange: () => ({}) });
		const anchor = vi.fn(() => { throw new Error('Image pages have no text range'); });
		view.resolveNavigation.mockReturnValue({ index: 0, anchor });
		const locator = { type: 'cfi' as const, value: 'epubcfi(/6/2)', rect: { x: 0.1, y: 0.2, width: 0.25, height: 0.2 } };
		expect(reader.getInsertionBounds(locator)).toMatchObject({ left: 144, top: 246, width: 100, height: 40 });
		expect(anchor).not.toHaveBeenCalled();
	});

	it('captures a real CFI and normalized click placement, then tracks the saved anchor geometry', async () => {
		const { reader, view, doc, iframe } = await openEngine();
		Object.assign(doc.defaultView, { innerWidth: 200, innerHeight: 100 });
		const node = { ownerDocument: doc, nodeType: 3 };
		let anchorTop = 20;
		const range = {
			startContainer: node, startOffset: 4, setStart: vi.fn(), collapse: vi.fn(),
			getBoundingClientRect: () => rectangle(30, anchorTop, 0, 10)
		};
		Object.assign(doc, {
			createRange: () => range,
			caretPositionFromPoint: vi.fn(() => ({ offsetNode: node, offset: 4 }))
		});
		view.resolveNavigation.mockReturnValue({
			index: 0, anchor: () => ({ startContainer: node, startOffset: 4 })
		});
		const insert = vi.fn();
		const unsubscribe = reader.subscribeInsertion(insert);
		const click = Object.assign(new Event('click', { cancelable: true }), { clientX: 60, clientY: 25 });
		doc.dispatchEvent(click);
		expect(click.defaultPrevented).toBe(true);
		expect(view.getCFI).toHaveBeenLastCalledWith(0, range);
		expect(insert).toHaveBeenCalledWith({
			locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/2)',
				rect: { x: 0.3, y: 0.05, width: 0.25, height: 0.2 } }, position: 0
		});
		const locator = insert.mock.calls[0][0].locator;
		Object.assign(view.renderer, { getContents: () => [{ doc, index: 0 }] });
		expect(reader.insertionAt(224, 256)).toMatchObject({
			locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/2)', rect: { x: 0.3, y: 0.05 } }
		});
		const first = reader.getInsertionBounds(locator)!;
		expect(first).toMatchObject({ left: 224, top: 256, width: 100, height: 40 });
		anchorTop = 30;
		expect(reader.getInsertionBounds(locator)!.top).toBe(first.top + 20);
		anchorTop = 110;
		expect(reader.getInsertionBounds(locator)).toBeNull();
		anchorTop = 20;
		iframe.isConnected = false;
		expect(reader.getInsertionBounds(locator)).toBeNull();
		unsubscribe();
		doc.dispatchEvent(Object.assign(new Event('click'), { clientX: 60, clientY: 25 }));
		expect(insert).toHaveBeenCalledTimes(1);
	});
});

describe('Foliate current-page bookmarks', () => {
	it('resolves bookmark anchors against the visible range after reflow and excludes the next page boundary', async () => {
		const { reader, view, doc } = await openEngine();
		const start = { ownerDocument: doc };
		let targetOffset = 25;
		let targetIndex = 0;
		const visible = (from: number, to: number) => ({
			startContainer: start, startOffset: from,
			cloneRange: () => ({ startOffset: to, collapse: vi.fn() })
		});
		Object.assign(doc, {
			createRange: () => ({
				startOffset: 0,
				setStart(_node: unknown, offset: number) { this.startOffset = offset; },
				collapse: vi.fn(),
				compareBoundaryPoints(_how: number, other: { startOffset: number }) {
					return this.startOffset - other.startOffset;
				}
			})
		});
		view.resolveNavigation.mockImplementation((...args: unknown[]) => ({
			index: args[0] === 'epubcfi(/6/2!/4/2)' ? 0 : targetIndex,
			anchor: () => ({ startContainer: start, startOffset: targetOffset })
		}));
		const bookmark = { type: 'cfi' as const, value: 'epubcfi(/6/2!/4/4:25)' };
		const relocate = (from: number, to: number) => view.dispatchEvent(new CustomEvent('relocate', {
			detail: { cfi: 'epubcfi(/6/2!/4/2)', fraction: 0.2, range: visible(from, to) }
		}));
		relocate(20, 40);
		expect(reader.isOnCurrentPage(bookmark)).toBe(true);
		relocate(15, 30);
		expect(reader.isOnCurrentPage(bookmark)).toBe(true);
		targetOffset = 30;
		expect(reader.isOnCurrentPage(bookmark)).toBe(false);
		targetOffset = 14;
		expect(reader.isOnCurrentPage(bookmark)).toBe(false);
		targetOffset = 15;
		expect(reader.isOnCurrentPage(bookmark)).toBe(true);
		targetIndex = 1;
		expect(reader.isOnCurrentPage(bookmark)).toBe(false);
	});

	it('matches image-only fixed-layout bookmarks by resolved section and provides a page label', async () => {
		const { reader, view } = await openEngine('cbz');
		view.resolveNavigation.mockImplementation((...args: unknown[]) => ({
			index: args[0] === 'epubcfi(/6/4)' ? 1 : 0
		}));
		view.dispatchEvent(new CustomEvent('relocate', {
			detail: { cfi: 'epubcfi(/6/2)', fraction: 0.1, range: null }
		}));
		expect(reader.getBookmarkText()).toBe('Page 1');
		expect(reader.isOnCurrentPage({ type: 'cfi', value: 'epubcfi(/6/2!/4/2)' })).toBe(true);
		expect(reader.isOnCurrentPage({ type: 'cfi', value: 'epubcfi(/6/4)' })).toBe(false);
	});
});

describe('Foliate element-boundary selections', () => {
	for (const boundary of ['element', 'partial-start', 'partial-end'] as const) {
		it(`round-trips ${boundary} boundaries through the upstream CFI codec without changing native geometry`, async () => {
			const { reader, doc, view, events } = await openEngine();
			const restored = { setStart: vi.fn(), setEnd: vi.fn() };
			type FixtureNode = {
				nodeType: number; nodeValue: string | null; childNodes: FixtureNode[];
				parentNode: FixtureNode | null; ownerDocument: object;
			};
			const cfiDocument = {
				documentElement: null as FixtureNode | null,
				createRange: () => restored
			};
			const node = (nodeType: number, nodeValue: string | null, parentNode: FixtureNode | null): FixtureNode => {
				const value = { nodeType, nodeValue, parentNode, childNodes: [], ownerDocument: cfiDocument };
				parentNode?.childNodes.push(value);
				return value;
			};
			const html = node(1, null, null);
			cfiDocument.documentElement = html;
			const body = node(1, null, html);
			const paragraph = node(1, null, body);
			const first = node(3, 'First ', paragraph);
			const span = node(1, null, paragraph);
			const middle = node(3, 'middle', span);
			const last = node(3, ' last', paragraph);
			const start = boundary === 'partial-start' ? first : paragraph;
			const end = boundary === 'partial-end' ? middle : paragraph;
			const startOffset = boundary === 'partial-start' ? 2 : boundary === 'partial-end' ? 1 : 0;
			const endOffset = boundary === 'partial-end' ? 3 : boundary === 'partial-start' ? 2 : 3;
			const selectedNodes = boundary === 'partial-start' ? [first, middle]
				: boundary === 'partial-end' ? [middle] : [first, middle, last];
			const normalized = {
				startContainer: start, endContainer: end, startOffset, endOffset,
				setStart(container: FixtureNode, offset: number) {
					this.startContainer = container; this.startOffset = offset;
				},
				setEnd(container: FixtureNode, offset: number) {
					this.endContainer = container; this.endOffset = offset;
				}
			};
			const nativeRange = {
				startContainer: start, endContainer: end, startOffset, endOffset,
				commonAncestorContainer: paragraph,
				intersectsNode: (candidate: FixtureNode) => selectedNodes.includes(candidate),
				cloneRange: () => normalized,
				getBoundingClientRect: () => doc.rect
			};
			let next = 0;
			Object.assign(doc, { createTreeWalker: () => ({ nextNode: () => [first, middle, last][next++] ?? null }) });
			doc.selection.getRangeAt.mockReturnValue(nativeRange as unknown as ReturnType<typeof doc.selection.getRangeAt>);
			view.getCFI.mockImplementationOnce((_index, range) => CFI.fromRange(range!));
			doc.dispatchEvent(new Event('selectionchange'));
			expect(events.error).not.toHaveBeenCalled();
			const selected = vi.mocked(events.selection).mock.calls.at(-1)![0]!;
			expect(selected.text).toBe('Selected text');
			expect(selected.locator.type).toBe('cfi');
			if (selected.locator.type !== 'cfi') throw new Error('Expected text CFI');
			CFI.toRange(cfiDocument as unknown as Document, CFI.parse(selected.locator.value));
			expect(restored.setStart).toHaveBeenCalledWith(
				boundary === 'partial-end' ? middle : first, boundary === 'partial-start' ? 2 : 0
			);
			expect(restored.setEnd).toHaveBeenCalledWith(
				boundary === 'element' ? last : middle, boundary === 'partial-end' ? 3 : boundary === 'element' ? 5 : 6
			);
			expect(nativeRange.startContainer).toBe(start);
			expect(nativeRange.endContainer).toBe(end);
			expect(nativeRange.startOffset).toBe(startOffset);
			expect(nativeRange.endOffset).toBe(endOffset);
			expect(reader.getSelectionBounds()).toEqual(rectangle(124, 246, 100, 24));
		});
	}
});

describe('Foliate relocation page numbers', () => {
	it('reports per-section page numbers only while the paginator publishes them', async () => {
		const { reader, view, events } = await openEngine();
		const display = { pagination: { fraction: 1 / 4, size: 1 / 4 } as { fraction?: number; size?: number } | null };
		Object.assign(reader as unknown as { display: unknown }, { display });
		const relocate = () => view.dispatchEvent(new CustomEvent('relocate', {
			detail: { cfi: 'epubcfi(/6/2!/4/2)', fraction: 0.2, range: null }
		}));
		relocate();
		expect(events.relocate).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2, pageCount: 4 }));
		display.pagination = { fraction: 0.4, size: 0.63 };
		relocate();
		const continuous = vi.mocked(events.relocate).mock.lastCall![0];
		expect(continuous).not.toHaveProperty('page');
		expect(continuous).not.toHaveProperty('pageCount');
	});
});

describe('foliate appearance styles', () => {
	for (const preset of BACKGROUNDS) {
		it(`applies ${preset.id} colours and tone without overriding links`, () => {
			const styles = foliateStyles(withBackground({
				...DEFAULT_SETTINGS, font: 'system', size: 130, spacing: 1.8
			}, preset.id));
			expect(styles).toContain(`background: ${preset.page} !important`);
			expect(styles).toContain(`color: ${preset.text} !important`);
			expect(styles).toContain(`color-scheme: ${preset.tone}`);
			expect(styles).toContain('font-family: system-ui');
			expect(styles).toContain('font-size: 130%');
			expect(styles).toContain('line-height: 1.8');
			expect(styles).toContain('::selection { background: #bfdbfe !important; color: #111827 !important; }');
			expect(styles).not.toMatch(/\ba\s*[{,]/);
		});
	}
});

describe('Foliate native selection geometry', () => {
	it('captures selection chapter and multiple paragraph classification metadata with its exact CFI', async () => {
		const { view, doc, events } = await openEngine();
		const range = doc.selection.getRangeAt();
		Object.assign(range, { intersectsNode: () => true });
		doc.selection.getRangeAt.mockReturnValue(range);
		Object.assign(doc, { querySelectorAll: () => [{}, {}] });
		Object.assign(view, { getProgressOf: () => ({ tocItem: { label: 'Selected chapter' } }) });
		view.dispatchEvent(new CustomEvent('relocate', {
			detail: { cfi: 'epubcfi(/6/2!/4/2)', fraction: 0.321, tocItem: { label: 'Visible chapter' } }
		}));
		doc.dispatchEvent(new Event('selectionchange'));
		expect(events.selection).toHaveBeenLastCalledWith({
			text: 'Selected text', fraction: 0.321, locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/2)' },
			chapter: 'Selected chapter', paragraphCount: 2
		});
	});

	it('makes scaled, bordered iframe geometry available during selection events and updates it live', async () => {
		const { reader, doc, events, iframe } = await openEngine();
		vi.mocked(events.selection).mockImplementation((selection) => {
			if (selection) expect(reader.getSelectionBounds()).toEqual(rectangle(124, 246, 100, 24));
		});
		const updated = vi.fn();
		reader.subscribeSelection(updated);
		doc.dispatchEvent(new Event('selectionchange'));
		expect(events.selection).toHaveBeenCalledWith(expect.objectContaining({ text: 'Selected text' }));
		expect(updated).toHaveBeenCalledOnce();
		iframe.getBoundingClientRect = () => rectangle(50, 80, 200, 100);
		doc.rect = rectangle(5, 6, 40, 10);
		expect(reader.getSelectionBounds()).toEqual(rectangle(57, 89, 40, 10));
	});

	it('walks nested iframe windows even when the embedding frames live inside shadow roots', async () => {
		const { reader, doc, outer, iframe } = await openEngine();
		const middle = new BookDocument();
		iframe.ownerDocument = middle;
		middle.defaultView.frameElement = frame(outer, rectangle(20, 30, 100, 50));
		doc.dispatchEvent(new Event('mouseup'));
		expect(reader.getSelectionBounds()).toEqual(rectangle(83, 154.5, 50, 12));
	});

	it('returns null for collapsed, whitespace, zero-area and detached selections and clears book ranges', async () => {
		const { reader, doc, events, iframe } = await openEngine();
		doc.dispatchEvent(new Event('selectionchange'));
		doc.selection.toString = () => '  ';
		expect(reader.getSelectionBounds()).toBeNull();
		doc.selection.toString = () => 'Selected text';
		doc.rect = rectangle(0, 0, 0, 10);
		expect(reader.getSelectionBounds()).toBeNull();
		doc.rect = rectangle(10, 20, 50, 12);
		iframe.isConnected = false;
		expect(reader.getSelectionBounds()).toBeNull();
		iframe.isConnected = true;
		doc.selection.isCollapsed = true;
		doc.dispatchEvent(new Event('selectionchange'));
		expect(events.selection).toHaveBeenLastCalledWith(null);
		expect(reader.getSelectionBounds()).toBeNull();
		doc.selection.isCollapsed = false;
		doc.dispatchEvent(new Event('selectionchange'));
		const updated = vi.fn();
		reader.subscribeSelection(updated);
		reader.clearSelection();
		expect(doc.selection.removeAllRanges).toHaveBeenCalledOnce();
		expect(events.selection).toHaveBeenLastCalledWith(null);
		expect(updated).toHaveBeenCalledOnce();
		expect(reader.getSelectionBounds()).toBeNull();
	});

	it('notifies subscribers after events, on inner and shadow-root scrolling/resizing, with cleanup', async () => {
		const { reader, doc, view, outer, iframe, events } = await openEngine();
		const calls: string[] = [];
		const reasons = vi.fn();
		reader.subscribeSelection(reasons);
		vi.mocked(events.selection).mockImplementation(() => { calls.push('selection'); });
		const unsubscribe = reader.subscribeSelection(() => { calls.push('bounds'); });
		doc.dispatchEvent(new Event('selectionchange'));
		expect(calls).toEqual(['selection', 'bounds']);
		expect(reasons).toHaveBeenLastCalledWith(undefined);
		calls.length = 0;
		for (const target of [doc, view.shadowRoot, view.renderer.shadowRoot, outer, iframe.root]) {
			target.dispatchEvent(new Event('scroll'));
		}
		doc.defaultView.dispatchEvent(new Event('resize'));
		outer.defaultView.dispatchEvent(new Event('resize'));
		expect(calls).toEqual(Array(7).fill('bounds'));
		expect(reasons).toHaveBeenLastCalledWith('geometry');
		view.dispatchEvent(new CustomEvent('load', { detail: { doc: new BookDocument(), index: 1 } }));
		expect(calls).toHaveLength(8);
		expect(reasons).toHaveBeenLastCalledWith('geometry');
		unsubscribe();
		doc.dispatchEvent(new Event('scroll'));
		expect(calls).toHaveLength(8);
		const keyboard = vi.fn();
		const unsubscribeKeyboard = reader.subscribeSelectionKeyboard(keyboard);
		doc.dispatchEvent(new Event('keydown'));
		expect(keyboard).toHaveBeenCalledOnce();
		unsubscribeKeyboard();
		doc.dispatchEvent(new Event('keydown'));
		expect(keyboard).toHaveBeenCalledOnce();
		await reader.destroy();
		expect(reader.getSelectionBounds()).toBeNull();
		readers.splice(readers.indexOf(reader), 1);
	});
});

describe('Foliate annotation shapes', () => {
	async function paintNote(rects: ReturnType<typeof rectangle>[], doc?: unknown, color = 'yellow') {
		const { view } = await openEngine();
		const mark = new Svg('g');
		engine.highlight.mockReturnValue(mark);
		let painted: Svg | undefined;
		view.draw.mockImplementation((shape, options) => {
			painted = shape(rects, options);
		});
		view.dispatchEvent(new CustomEvent('draw-annotation', {
			detail: { annotation: { id: 'commented', color, hasNote: true }, draw: view.draw, doc }
		}));
		return painted;
	}

	it('adds a small note icon on the last text rect and removes it when the note is cleared', async () => {
		const { reader, view } = await openEngine();
		const mark = new Svg('g');
		engine.highlight.mockReturnValue(mark);
		let painted: Svg | null = null;
		view.draw.mockImplementation((shape, options) => {
			painted = shape([rectangle(10, 20, 50, 12), rectangle(8, 40, 30, 12)], options);
		});
		const annotation: ReaderAnnotation = {
			id: 'commented', color: 'yellow', hasNote: true,
			locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/2)' }
		};
		const openComment = vi.fn();
		reader.subscribeAnnotation(openComment);
		await reader.addAnnotation(annotation);
		expect(view.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ hasNote: true }));
		expect(painted!.children[0]).toBe(mark);
		expect(painted!.children[1]).toMatchObject({
			tag: 'svg', attributes: {
				x: '42', y: '36', width: '20', height: '20', 'data-annotation-note': 'true', role: 'button', tabindex: '0'
			}
		});
		painted!.children[1].listeners.get('click')!(new Event('click'));
		expect(openComment).toHaveBeenLastCalledWith('commented');
		const space = Object.assign(new Event('keydown'), { key: ' ' });
		painted!.children[1].listeners.get('keydown')!(space);
		expect(openComment).toHaveBeenCalledTimes(2);
		await reader.addAnnotation({ ...annotation, hasNote: false });
		expect(painted).toBe(mark);
	});

	it('tints the note icon with the comment colour while the mark keeps the saturated hue', async () => {
		const painted = await paintNote([rectangle(10, 20, 50, 12)], undefined, 'green');
		// The marker body is the pastel note tint; only the highlight underneath uses the mark ink.
		expect(painted!.children[1].children[0]).toMatchObject({
			tag: 'path', attributes: { fill: '#d9f2d0', stroke: '#493d1b' }
		});
		expect(engine.highlight).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ color: '#4ade80' }));
	});

	it('moves the note icon left of the selection when the text reaches the right page edge', async () => {
		const painted = await paintNote([rectangle(10, 20, 50, 12), rectangle(25, 40, 25, 12)], {
			documentElement: { clientWidth: 70, clientHeight: 200 },
			defaultView: { getComputedStyle: () => ({ writingMode: 'horizontal-tb' }) }
		});
		// 54px would end at 74px, past the 70px viewport, so it flips into the 4px gap on the left.
		expect(painted!.children[1]).toMatchObject({
			tag: 'svg', attributes: { x: '1', y: '36', width: '20', height: '20' }
		});
	});

	it('places the note icon below the last line in vertical writing', async () => {
		const painted = await paintNote([rectangle(10, 20, 50, 12), rectangle(8, 40, 30, 12)], {
			documentElement: { clientWidth: 200, clientHeight: 200 },
			defaultView: { getComputedStyle: () => ({ writingMode: 'vertical-rl' }) }
		});
		// Vertical writing puts the icon after the column at x = 38 + 4 and below the line at y = 52 + 4.
		expect(painted!.children[1]).toMatchObject({
			tag: 'svg', attributes: { x: '42', y: '56', width: '20', height: '20' }
		});
	});

	it('flips the note icon left of the column when vertical text reaches the right page edge', async () => {
		const last = rectangle(35, 40, 25, 12);
		const painted = await paintNote([rectangle(10, 20, 50, 12), last], {
			documentElement: { clientWidth: 70, clientHeight: 200 },
			defaultView: { getComputedStyle: () => ({ writingMode: 'vertical-rl' }) }
		});
		// 64px would end at 84px, past the 70px viewport, so it flips into the 4px gap on the left.
		expect(painted!.children[1]).toMatchObject({
			tag: 'svg', attributes: { x: '11', y: '56', width: '20', height: '20' }
		});
		const marker = painted!.children[1];
		const x = Number(marker.attributes.x);
		expect(x + 20).toBeLessThanOrEqual(last.left);
	});

	it('falls back to the window width when the frame root has not been laid out yet', async () => {
		const painted = await paintNote([rectangle(10, 20, 50, 12), rectangle(8, 40, 30, 12)], {
			documentElement: { clientWidth: 0, clientHeight: 0 },
			defaultView: { innerWidth: 400, innerHeight: 300, getComputedStyle: () => ({ writingMode: 'horizontal-tb' }) }
		});
		// A 0px root width must fall through to the 400px window instead of pinning the icon at 0,0.
		expect(painted!.children[1]).toMatchObject({
			tag: 'svg', attributes: { x: '42', y: '36', width: '20', height: '20' }
		});
	});

	it('tags the returned root element with the annotation id and draws no outline by default', async () => {
		const painted = await paintNote([rectangle(10, 20, 50, 12)]);
		expect(painted!.attributes['data-annotation-id']).toBe('commented');
		// Only the returned root carries the id, so the shape inside a note group stays untagged.
		expect(painted!.children[0].attributes['data-annotation-id']).toBeUndefined();
		expect(engine.outline).not.toHaveBeenCalled();
	});

	it('appends the selected outline last, above the mark and its note marker', async () => {
		const { reader, view } = await openEngine();
		const mark = new Svg('g');
		const outline = new Svg('g');
		engine.highlight.mockReturnValue(mark);
		engine.outline.mockReturnValue(outline);
		let painted: Svg | undefined;
		view.draw.mockImplementation((shape, options) => {
			painted = shape([rectangle(10, 20, 50, 12)], options);
		});
		await reader.addAnnotation({
			id: 'commented', color: 'yellow', hasNote: true,
			locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/2)' }
		});
		expect(painted!.children).toEqual([mark, expect.objectContaining({ tag: 'svg' })]);
		expect(engine.outline).not.toHaveBeenCalled();
		reader.setSelectedAnnotation('commented');
		expect(engine.outline).toHaveBeenCalledWith([rectangle(10, 20, 50, 12)], {
			color: 'var(--shell-active)', width: 2, padding: 2, radius: 2
		});
		expect(painted!.children.at(-1)).toBe(outline);
		expect(outline.style.values.stroke).toBe('var(--shell-active)');
	});

	it('redraws the previous and the new annotation when the selection switches', async () => {
		const { reader, view } = await openEngine();
		const rects: Record<string, ReturnType<typeof rectangle>[]> = {
			first: [rectangle(10, 20, 50, 12)],
			second: [rectangle(8, 40, 30, 12)]
		};
		let current: ReturnType<typeof rectangle>[] = [];
		engine.highlight.mockImplementation(() => new Svg('g'));
		engine.outline.mockImplementation(() => new Svg('g'));
		view.draw.mockImplementation((shape, options) => { shape(current, options); });
		view.addAnnotation.mockImplementation(async (annotation: unknown) => {
			current = rects[(annotation as { id?: string }).id ?? ''];
			view.dispatchEvent(new CustomEvent('draw-annotation', { detail: { annotation, draw: view.draw } }));
		});
		await reader.addAnnotation({ id: 'first', color: 'yellow', locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/2)' } });
		await reader.addAnnotation({ id: 'second', color: 'green', locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/4)' } });
		expect(engine.outline).not.toHaveBeenCalled();
		reader.setSelectedAnnotation('first');
		expect(engine.outline.mock.calls.map(([callRects]) => callRects)).toEqual([rects.first]);
		reader.setSelectedAnnotation('second');
		expect(engine.outline.mock.calls.map(([callRects]) => callRects)).toEqual([rects.first, rects.second]);
	});

	it('keeps fixed-layout pages outline-free when a selection is set', async () => {
		const { reader, view } = await openEngine('cbz');
		engine.outline.mockImplementation(() => new Svg('g'));
		await reader.addAnnotation({
			id: 'page', color: 'yellow', locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/2)' }
		});
		reader.setSelectedAnnotation('page');
		expect(engine.outline).not.toHaveBeenCalled();
		expect(view.addAnnotation).not.toHaveBeenCalled();
	});

	for (const [style, shape] of [
		[undefined, engine.highlight], ['highlight', engine.highlight],
		['underline', engine.underline], ['strikeout', engine.strikethrough]
	] as const) {
		it(`uses the upstream ${style ?? 'default'} shape`, async () => {
			const { reader, view } = await openEngine();
			const element = { setAttribute: vi.fn() };
			shape.mockReturnValue(element);
			const annotation: ReaderAnnotation = {
				id: 'saved', color: 'yellow', style,
				locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/2)' }
			};
			await reader.addAnnotation(annotation);
			expect(view.addAnnotation).toHaveBeenCalledWith({
				id: 'saved', value: 'epubcfi(/6/2!/4/2)', color: 'yellow', style
			});
			expect(shape).toHaveBeenCalledOnce();
			expect(shape).toHaveBeenCalledWith([], expect.objectContaining({ color: expect.any(String) }));
			if (style === 'strikeout') expect(shape).toHaveBeenCalledWith([], expect.objectContaining({ color: '#000000' }));
			expect(element.setAttribute).toHaveBeenCalledWith('data-annotation-style', style ?? 'highlight');
		});
	}

	it('keeps fixed comic-page outlines regardless of text annotation style', async () => {
		const { reader, view, doc } = await openEngine('cbz');
		const annotation: ReaderAnnotation = {
			id: 'page', color: 'yellow', style: 'strikeout',
			locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/2)' }
		};
		await reader.addAnnotation(annotation);
		expect(doc.documentElement.style.outline).toMatch(/^4px solid /);
		expect(view.addAnnotation).not.toHaveBeenCalled();
		expect(engine.strikethrough).not.toHaveBeenCalled();
		await reader.removeAnnotation(annotation);
		expect(doc.documentElement.style.outline).toBe('');
	});
});
