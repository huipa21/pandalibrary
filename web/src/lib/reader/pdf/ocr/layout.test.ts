import { describe, expect, it } from 'vitest';
import { buildFlowLayout, selectFlowWords } from './layout.js';
import type { OcrPage, OcrWord } from './types.js';

function word(text: string, x: number, y: number, width: number, height: number): OcrWord {
	return { text, box: { x, y, width, height }, conf: 99 };
}

function line(text: string, x: number, y: number, width: number, height = 0.03): OcrPage['lines'][number] {
	return { text, box: { x, y, width, height }, words: [word(text, x, y, width, height)] };
}

function page(): OcrPage {
	return {
		width: 1000, height: 1400, createdAt: 1, lastUsedAt: 1,
		lines: [
			line('A spanning book title', 0.08, 0.04, 0.84, 0.05),
			line('left one', 0.08, 0.14, 0.36),
			line('right one', 0.56, 0.14, 0.36),
			line('left two', 0.08, 0.19, 0.36),
			line('right two', 0.56, 0.19, 0.36),
			line('cell a', 0.10, 0.31, 0.30),
			line('cell b', 0.58, 0.31, 0.30),
			line('cell c', 0.10, 0.36, 0.30),
			line('cell d', 0.58, 0.36, 0.30),
			line('left three', 0.08, 0.57, 0.36),
			line('right three', 0.56, 0.57, 0.36),
			line('Figure 1. A spanning caption', 0.16, 0.72, 0.68),
			line('left four', 0.08, 0.80, 0.36),
			line('right four', 0.56, 0.80, 0.36)
		],
		visual: [{ kind: 'table', box: { x: 0.08, y: 0.28, width: 0.86, height: 0.14 } }]
	};
}

function layout() {
	return buildFlowLayout(page(), 7);
}

function find(found: ReturnType<typeof layout>, text: string) {
	const result = found.words.find((entry) => entry.text === text);
	if (!result) throw new Error(`Missing word ${text}`);
	return result;
}

describe('OCR flow layout', () => {
	it('detects a two-column gutter and keeps the title as an atomic top span', () => {
		const found = layout();
		expect(found.fallback).toBe(false);
		expect(found.gutter).toMatchObject({ x0: expect.any(Number), x1: expect.any(Number) });
		expect(found.spans[0]).toMatchObject({ kind: 'title', visual: false });
		expect(found.spans.some((span) => span.kind === 'table' && span.visual)).toBe(true);
		expect(found.spans.some((span) => span.kind === 'figure')).toBe(true);
	});

	it('reads left then right inside each body region, with spans between regions', () => {
		const found = layout();
		expect(found.words.map((entry) => entry.text)).toEqual([
			'A spanning book title',
			'left one', 'left two', 'right one', 'right two',
			'cell a', 'cell b', 'cell c', 'cell d',
			'left three', 'right three',
			'Figure 1. A spanning caption',
			'left four', 'right four'
		]);
	});

	it('keeps a same-column drag inside that column and omits the table', () => {
		const found = layout();
		const words = selectFlowWords(found, find(found, 'left two'), find(found, 'left three'));
		expect(words.map((entry) => entry.text)).toEqual(['left two', 'left three']);
	});

	it('includes spans and both columns for a cross-column drag', () => {
		const found = layout();
		const words = selectFlowWords(found, find(found, 'left two'), find(found, 'right three'));
		expect(words.map((entry) => entry.text)).toEqual([
			'left two', 'right one', 'right two', 'cell a', 'cell b', 'cell c', 'cell d', 'left three', 'right three'
		]);
	});

	it('keeps the endpoint column plus the touched span for a body-to-span drag', () => {
		const found = layout();
		const words = selectFlowWords(found, find(found, 'left two'), find(found, 'cell a'));
		expect(words.map((entry) => entry.text)).toEqual(['left two', 'cell a']);
	});

	it('does not select a figure label outside an explicit rectangle', () => {
		const found = layout();
		const label = find(found, 'left three');
		label.selectable = false;
		const words = selectFlowWords(found, find(found, 'left two'), find(found, 'left three'));
		expect(words.map((entry) => entry.text)).not.toContain('left three');
	});
});
