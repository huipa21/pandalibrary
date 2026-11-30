import { describe, expect, it } from 'vitest';
import { detectVisualBlocks } from './visual.js';

function canvas(width = 200, height = 200): Uint8ClampedArray {
	const pixels = new Uint8ClampedArray(width * height * 4);
	pixels.fill(255);
	return pixels;
}

function black(pixels: Uint8ClampedArray, width: number, x: number, y: number): void {
	const index = (y * width + x) * 4;
	pixels[index] = pixels[index + 1] = pixels[index + 2] = 0;
}

describe('raster table detection', () => {
	it('finds a ruled table and normalizes its box', () => {
		const pixels = canvas();
		for (const y of [40, 60, 80, 100, 120]) for (let x = 40; x <= 160; x++) black(pixels, 200, x, y);
		for (const x of [40, 160]) for (let y = 40; y <= 120; y++) black(pixels, 200, x, y);
		const found = detectVisualBlocks(pixels, 200, 200);
		expect(found).toHaveLength(1);
		expect(found[0].kind).toBe('table');
		expect(found[0].box.x).toBeCloseTo(0.2);
		expect(found[0].box.y).toBeCloseTo(0.2);
		expect(found[0].box.width).toBeCloseTo(0.6, 1);
		expect(found[0].box.height).toBeCloseTo(0.4, 1);
	});

	it('keeps separate ruled tables as separate bands', () => {
		const pixels = canvas();
		for (const y of [20, 40, 60, 140, 160, 180]) for (let x = 40; x <= 160; x++) black(pixels, 200, x, y);
		for (const x of [40, 160]) for (let y = 20; y <= 180; y++) black(pixels, 200, x, y);
		const found = detectVisualBlocks(pixels, 200, 200);
		expect(found.filter((block) => block.kind === 'table')).toHaveLength(2);
	});

	it('finds a large raster figure after masking OCR text', () => {
		const pixels = canvas();
		for (let y = 40; y <= 130; y++) for (let x = 40; x <= 160; x++) black(pixels, 200, x, y);
		const lines = [{
			text: 'Figure 1. Caption', box: { x: 0.1, y: 0.7, width: 0.8, height: 0.04 },
			words: [{ text: 'Figure 1. Caption', box: { x: 0.1, y: 0.7, width: 0.8, height: 0.04 }, conf: 99 }]
		}];
		const found = detectVisualBlocks(pixels, 200, 200, lines);
		expect(found.some((block) => block.kind === 'figure')).toBe(true);
	});

	it('does not treat ordinary text lines as a table', () => {
		const pixels = canvas();
		for (const y of [40, 60, 80]) for (let x = 20; x <= 180; x++) black(pixels, 200, x, y);
		expect(detectVisualBlocks(pixels, 200, 200)).toEqual([]);
	});

	it('rejects a page border that would otherwise look like a full-page table', () => {
		const pixels = canvas();
		for (const y of [2, 197]) for (let x = 2; x <= 197; x++) black(pixels, 200, x, y);
		for (const x of [2, 197]) for (let y = 2; y <= 197; y++) black(pixels, 200, x, y);
		expect(detectVisualBlocks(pixels, 200, 200)).toEqual([]);
	});
});
