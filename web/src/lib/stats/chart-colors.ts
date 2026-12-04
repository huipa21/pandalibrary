/**
 * Green depth ramp for statistics series. Deeper green for higher-rank series; assigned by
 * value rank, activity rank, or series order, never per-book identity.
 */
const RAMP_DEEPEST = 100;
/** Lightest step stays at or above 3:1 against a white card, so the weakest fill is readable. */
const RAMP_LIGHTEST = 70;

/** Clamped mix percent for a rank: 100 for the deepest (rank 0), 70 for the lightest. */
function rampPercent(rank: number, count: number): number {
	if (count <= 1) return RAMP_DEEPEST;
	if (!Number.isFinite(rank)) return RAMP_LIGHTEST;
	const bounded = Math.min(Math.max(rank, 0), count - 1);
	return Math.round(RAMP_DEEPEST - (bounded / (count - 1)) * (RAMP_DEEPEST - RAMP_LIGHTEST));
}

/** Green depth for a series: rank 0 = deepest green, later ranks lighter; out-of-range ranks clamp. */
export function rampColor(rank: number, count: number): string {
	if (count <= 1) return 'var(--chart-accent)';
	return `color-mix(in srgb, var(--chart-accent) ${rampPercent(rank, count)}%, var(--shell-surface))`;
}

/** Rank map keyed by datum key: rank 0 = highest value. Ties broken by input order. */
export function rankByKey(data: ReadonlyArray<{ key: string; value: number }>): Map<string, number> {
	const ranks = new Map<string, number>();
	data
		.map((_, index) => index)
		.sort((a, b) => data[b].value - data[a].value || a - b)
		.forEach((index, position) => ranks.set(data[index].key, position));
	return ranks;
}

/** Rank map keyed by book id: rank 0 = highest active_seconds, ties broken by book id ascending. */
export function rankByActivity(books: ReadonlyArray<{ book_id: number; active_seconds: number }>): Map<number, number> {
	const ranks = new Map<number, number>();
	books
		.toSorted((a, b) => b.active_seconds - a.active_seconds || a.book_id - b.book_id)
		.forEach((book, position) => ranks.set(book.book_id, position));
	return ranks;
}
