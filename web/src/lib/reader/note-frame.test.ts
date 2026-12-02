import { beforeEach, describe, expect, it } from 'vitest';
import {
	defaultNoteFrame,
	clampNoteFrame,
	NOTE_DEFAULT_HEIGHT,
	NOTE_DEFAULT_WIDTH,
	NOTE_GAP,
	NOTE_MIN_HEIGHT,
	NOTE_MIN_WIDTH,
	placeNoteFrame,
	recallNoteFrame,
	rememberNoteFrame,
	resizeNoteFrame
} from './note-frame.js';

const bounds = { width: 1000, height: 800 };
const surface = { left: 0, top: 0, right: 360, bottom: 640 };

describe('clampNoteFrame', () => {
	it('enforces the note minima', () => {
		expect(clampNoteFrame({ x: 400, y: 300, width: 100, height: 50 }, bounds))
			.toEqual({ x: 400, y: 300, width: NOTE_MIN_WIDTH, height: NOTE_MIN_HEIGHT });
	});

	it('keeps the gap on all four sides', () => {
		expect(clampNoteFrame({ x: -50, y: -50, width: 240, height: 200 }, bounds)).toEqual({ x: NOTE_GAP, y: NOTE_GAP, width: 240, height: 200 });
		expect(clampNoteFrame({ x: 900, y: 900, width: 240, height: 200 }, bounds))
			.toEqual({ x: 1000 - NOTE_GAP - 240, y: 800 - NOTE_GAP - 200, width: 240, height: 200 });
	});

	it('caps the size to the bounds', () => {
		expect(clampNoteFrame({ x: 50, y: 50, width: 5000, height: 5000 }, bounds))
			.toEqual({ x: NOTE_GAP, y: NOTE_GAP, width: 1000 - NOTE_GAP * 2, height: 800 - NOTE_GAP * 2 });
	});
});

describe('resizeNoteFrame', () => {
	const start = { x: 100, y: 100, width: 300, height: 300 };

	it('moves the origin on the north edge and keeps the bottom edge', () => {
		const next = resizeNoteFrame(start, 0, 40, 'n', bounds);
		expect(next.y).toBe(140);
		expect(next.height).toBe(260);
		expect(next.y + next.height).toBe(start.y + start.height);
	});

	it('moves the origin on the west edge and keeps the right edge', () => {
		const next = resizeNoteFrame(start, 40, 0, 'w', bounds);
		expect(next.x).toBe(140);
		expect(next.width).toBe(260);
		expect(next.x + next.width).toBe(start.x + start.width);
	});

	it('keeps the origin on the south edge', () => {
		expect(resizeNoteFrame(start, 0, 40, 's', bounds)).toEqual({ x: 100, y: 100, width: 300, height: 340 });
	});

	it('keeps the origin on the east edge', () => {
		expect(resizeNoteFrame(start, 40, 0, 'e', bounds)).toEqual({ x: 100, y: 100, width: 340, height: 300 });
	});

	it('grows both axes on the south-east corner', () => {
		expect(resizeNoteFrame(start, 40, 40, 'se', bounds)).toEqual({ x: 100, y: 100, width: 340, height: 340 });
	});

	it('stops at the minima without moving past the fixed edge', () => {
		expect(resizeNoteFrame(start, -900, -900, 'se', bounds)).toEqual({ x: 100, y: 100, width: NOTE_MIN_WIDTH, height: NOTE_MIN_HEIGHT });
		const north = resizeNoteFrame(start, 0, 900, 'n', bounds);
		expect(north.height).toBe(NOTE_MIN_HEIGHT);
		expect(north.y + north.height).toBe(start.y + start.height);
		const west = resizeNoteFrame(start, 900, 0, 'w', bounds);
		expect(west.width).toBe(NOTE_MIN_WIDTH);
		expect(west.x + west.width).toBe(start.x + start.width);
	});

	it('clamps every edge to the bounds gap', () => {
		expect(resizeNoteFrame({ x: 700, y: 100, width: 250, height: 250 }, 500, 0, 'e', bounds).width)
			.toBe(1000 - NOTE_GAP - 700);
		expect(resizeNoteFrame({ x: 100, y: 100, width: 250, height: 250 }, -500, 0, 'w', bounds).x).toBe(NOTE_GAP);
		expect(resizeNoteFrame({ x: 100, y: 100, width: 300, height: 300 }, 0, -500, 'n', bounds).y).toBe(NOTE_GAP);
		expect(resizeNoteFrame({ x: 100, y: 500, width: 300, height: 250 }, 0, 500, 's', bounds).height)
			.toBe(800 - NOTE_GAP - 500);
	});
});

describe('placeNoteFrame', () => {
	it('centres the note over the anchor', () => {
		const placed = placeNoteFrame({ left: 100, top: 500, right: 260, bottom: 520 }, { width: 240, height: 300 }, surface);
		expect(placed.x).toBe(60);
		expect(placed.width).toBe(240);
		expect(placed.height).toBe(300);
	});

	it('flips below the anchor when there is no room above', () => {
		expect(placeNoteFrame({ left: 100, top: 300, right: 260, bottom: 320 }, { width: 240, height: 300 }, surface))
			.toEqual({ x: 60, y: 328, width: 240, height: 300 });
	});
});

describe('defaultNoteFrame', () => {
	it('sits in the top-right corner with the gap', () => {
		expect(defaultNoteFrame({ width: 1200, height: 800 }))
			.toEqual({ x: 1200 - NOTE_GAP - NOTE_DEFAULT_WIDTH, y: NOTE_GAP, width: NOTE_DEFAULT_WIDTH, height: NOTE_DEFAULT_HEIGHT });
	});

	it('caps to a surface smaller than the defaults', () => {
		expect(defaultNoteFrame({ width: 300, height: 260 })).toEqual({ x: 8, y: NOTE_GAP, width: 284, height: 244 });
	});
});

describe('note frame memory', () => {
	const alpha = { x: 10, y: 20, width: NOTE_DEFAULT_WIDTH, height: NOTE_DEFAULT_HEIGHT };

	beforeEach(() => {
		rememberNoteFrame('alpha', alpha);
	});

	it('round-trips a remembered frame', () => {
		expect(recallNoteFrame('alpha')).toEqual(alpha);
	});

	it('isolates frames by key', () => {
		rememberNoteFrame('beta', { ...alpha, x: 99 });
		expect(recallNoteFrame('alpha')).toEqual(alpha);
		expect(recallNoteFrame('beta')).toEqual({ ...alpha, x: 99 });
		expect(recallNoteFrame('missing')).toBeNull();
	});

	it('hands back a copy so callers cannot corrupt the store', () => {
		const recalled = recallNoteFrame('alpha');
		recalled!.x = -1;
		expect(recallNoteFrame('alpha')).toEqual(alpha);
	});
});
