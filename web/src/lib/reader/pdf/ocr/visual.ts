import type { NormalizedRect } from '../types.js';
import type { OcrLine, OcrVisualBlock } from './types.js';

const DARK = 170;
const MIN_RULE = 0.42;

/**
 * Detects raster-only layout blocks. Tables come from long ruled lines; figures
 * come from large dark components that remain after OCR text boxes are masked.
 * Both detectors are deliberately conservative and fall back to text spans.
 */
export function detectVisualBlocks(
	pixels: Uint8ClampedArray,
	width: number,
	height: number,
	lines: readonly OcrLine[] = []
): OcrVisualBlock[] {
	if (width < 8 || height < 8 || pixels.length < width * height * 4) return [];
	const tables = detectTables(pixels, width, height);
	const figures = detectFigures(pixels, width, height, lines)
		.filter((figure) => !tables.some((table) => overlapRatio(figure.box, table.box) > 0.35));
	return [...tables, ...figures].slice(0, 5);
}

function detectTables(pixels: Uint8ClampedArray, width: number, height: number): OcrVisualBlock[] {
	const step = Math.max(1, Math.ceil(Math.max(width, height) / 1400));
	const gridWidth = Math.ceil(width / step);
	const gridHeight = Math.ceil(height / step);
	const dark = new Uint8Array(gridWidth * gridHeight);
	const samples = [0.2, 0.5, 0.8];
	for (let y = 0; y < gridHeight; y++) {
		for (let x = 0; x < gridWidth; x++) {
			let found = 0;
			for (const sy of samples) {
				for (const sx of samples) {
					const sourceX = Math.min(width - 1, Math.floor((x + sx) * step));
					const sourceY = Math.min(height - 1, Math.floor((y + sy) * step));
					if (pixels[(sourceY * width + sourceX) * 4] < DARK) found = 1;
				}
			}
			dark[y * gridWidth + x] = found;
		}
	}
	const rows: number[] = [];
	const columns: number[] = [];
	const rowMinimum = Math.max(10, Math.floor(gridWidth * MIN_RULE));
	const columnMinimum = Math.max(10, Math.floor(gridHeight * 0.16));
	for (let y = 0; y < gridHeight; y++) {
		let run = 0;
		let longest = 0;
		const offset = y * gridWidth;
		for (let x = 0; x < gridWidth; x++) {
			run = dark[offset + x] ? run + 1 : 0;
			if (run > longest) longest = run;
		}
		if (longest >= rowMinimum) rows.push(y);
	}
	for (let x = 0; x < gridWidth; x++) {
		let run = 0;
		let longest = 0;
		for (let y = 0; y < gridHeight; y++) {
			run = dark[y * gridWidth + x] ? run + 1 : 0;
			if (run > longest) longest = run;
		}
		if (longest >= columnMinimum) columns.push(x);
	}
	const horizontal = groups(rows);
	const vertical = groups(columns);
	if (horizontal.length < 2 || vertical.length < 2) return [];
	const x0 = Math.min(...vertical.map((group) => group.start)) / gridWidth;
	const x1 = Math.max(...vertical.map((group) => group.end)) / gridWidth;
	const candidates: NormalizedRect[] = [];
	for (let index = 0; index < horizontal.length - 1; index++) {
		const top = horizontal[index];
		const bottom = horizontal[index + 1];
		// A gap larger than this is body text between separate tables, not a row.
		if (bottom.start - top.end > gridHeight * 0.12) continue;
		candidates.push({
			x: x0,
			y: top.start / gridHeight,
			width: x1 - x0,
			height: (bottom.end - top.start) / gridHeight
		});
	}
	return mergeBoxes(candidates)
		.filter((box) => box.width >= 0.18 && box.height >= 0.02)
		// A page border has two long horizontal and vertical rules; it is not a table.
		.filter((box) => !(box.width > 0.95 && box.height > 0.85))
		.filter((box) => !(box.width > 0.95 && box.height < 0.06))
		.map((box) => ({ kind: 'table', box }));
}

function detectFigures(
	pixels: Uint8ClampedArray,
	width: number,
	height: number,
	lines: readonly OcrLine[]
): OcrVisualBlock[] {
	if (!lines.length) return [];
	const step = Math.max(1, Math.ceil(Math.max(width, height) / 360));
	const gridWidth = Math.ceil(width / step);
	const gridHeight = Math.ceil(height / step);
	const dark = new Uint8Array(gridWidth * gridHeight);
	const samples = [[0.3, 0.3], [0.7, 0.3], [0.3, 0.7], [0.7, 0.7]];
	for (let y = 0; y < gridHeight; y++) {
		for (let x = 0; x < gridWidth; x++) {
			let count = 0;
			for (const [sx, sy] of samples) {
				const sourceX = Math.min(width - 1, Math.floor((x + sx) * step));
				const sourceY = Math.min(height - 1, Math.floor((y + sy) * step));
				if (pixels[(sourceY * width + sourceX) * 4] < DARK) count++;
			}
			if (count >= 2) dark[y * gridWidth + x] = 1;
		}
	}
	const masked = new Uint8Array(dark.length);
	for (const line of lines) {
		const pad = 0.006;
		const x0 = Math.max(0, Math.floor((line.box.x - pad) * gridWidth));
		const x1 = Math.min(gridWidth, Math.ceil((line.box.x + line.box.width + pad) * gridWidth));
		const y0 = Math.max(0, Math.floor((line.box.y - pad) * gridHeight));
		const y1 = Math.min(gridHeight, Math.ceil((line.box.y + line.box.height + pad) * gridHeight));
		for (let y = y0; y < y1; y++) masked.fill(1, y * gridWidth + x0, y * gridWidth + x1);
	}
	const seen = new Uint8Array(dark.length);
	const found: Array<OcrVisualBlock & { score: number }> = [];
	for (let start = 0; start < dark.length; start++) {
		if (!dark[start] || masked[start] || seen[start]) continue;
		const stack = [start];
		seen[start] = 1;
		let minX = gridWidth;
		let maxX = -1;
		let minY = gridHeight;
		let maxY = -1;
		let count = 0;
		let edges = 0;
		while (stack.length) {
			const index = stack.pop()!;
			const x = index % gridWidth;
			const y = (index - x) / gridWidth;
			if (x < minX) minX = x;
			if (x > maxX) maxX = x;
			if (y < minY) minY = y;
			if (y > maxY) maxY = y;
			count++;
			if (x === 0 || x === gridWidth - 1 || y === 0 || y === gridHeight - 1) edges++;
			for (const next of [
				index - 1, index + 1, index - gridWidth, index + gridWidth
			]) {
				if (next < 0 || next >= dark.length || seen[next] || !dark[next] || masked[next]) continue;
				const nx = next % gridWidth;
				if (Math.abs(nx - x) > 1) continue;
				seen[next] = 1;
				stack.push(next);
			}
		}
		const boxWidth = (maxX - minX + 1) / gridWidth;
		const boxHeight = (maxY - minY + 1) / gridHeight;
		const area = count / dark.length;
		const density = count / ((maxX - minX + 1) * (maxY - minY + 1));
		if (area < 0.012 || boxWidth < 0.1 || boxHeight < 0.05 || edges >= 3) continue;
		if (boxWidth > 0.95 && boxHeight > 0.85) continue;
		if (density < 0.06) continue;
		found.push({
			kind: 'figure',
			box: {
				x: minX / gridWidth,
				y: minY / gridHeight,
				width: boxWidth,
				height: boxHeight
			},
			score: area
		});
	}
	return found.sort((a, b) => b.score - a.score).map(({ kind, box }) => ({ kind, box }));
}

function mergeBoxes(boxes: NormalizedRect[]): NormalizedRect[] {
	const merged: NormalizedRect[] = [];
	for (const box of boxes) {
		const existing = merged.find((other) =>
			box.x < other.x + other.width && box.x + box.width > other.x &&
			box.y <= other.y + other.height + 0.01 && box.y + box.height >= other.y - 0.01);
		if (!existing) {
			merged.push({ ...box });
			continue;
		}
		const right = Math.max(existing.x + existing.width, box.x + box.width);
		const bottom = Math.max(existing.y + existing.height, box.y + box.height);
		existing.x = Math.min(existing.x, box.x);
		existing.y = Math.min(existing.y, box.y);
		existing.width = right - existing.x;
		existing.height = bottom - existing.y;
	}
	return merged;
}

function overlapRatio(a: NormalizedRect, b: NormalizedRect): number {
	const width = Math.max(0, Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x));
	const height = Math.max(0, Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y));
	return width * height / Math.min(a.width * a.height, b.width * b.height);
}

function groups(values: readonly number[]): Array<{ start: number; end: number }> {
	const result: Array<{ start: number; end: number }> = [];
	for (const value of values) {
		const last = result.at(-1);
		if (last && value <= last.end + 2) last.end = value + 1;
		else result.push({ start: value, end: value + 1 });
	}
	return result;
}
