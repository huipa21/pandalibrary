<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { durationParts, formatDayMonth, formatDuration, formatMonthShort, formatWeekday } from './api.js';
	import { rampColor, rankByActivity } from './chart-colors.js';
	import type { PeriodUnit } from './periods.js';
	import { stackSegments, timelineBuckets, type TimelineBucket } from './recent-activity.js';
	import type { RecentBook, RecentDaily } from './recent-activity-types.js';

	interface Props {
		daily: readonly RecentDaily[];
		books: readonly RecentBook[];
		unit: PeriodUnit;
		weekly?: boolean;
	}
	let { daily, books, unit, weekly = false }: Props = $props();
	let selected = $state<number | null>(null);
	let hovered = $state<{ bucket: number; book: number } | null>(null);
	const locale = $derived(getLocale());
	const buckets = $derived(weekly ? timelineBuckets(daily, 'week') : timelineBuckets(daily, unit === 'year' ? 'month' : 'day'));
	const positive = $derived(buckets.some((bucket) => bucket.active_seconds > 0));
	const maximum = $derived(Math.max(0, ...buckets.map((bucket) => bucket.active_seconds)));
	const step = $derived(niceStep(maximum));
	const top = $derived(step * Math.max(1, Math.ceil(maximum / step)));
	const ticks = $derived(Array.from({ length: Math.floor(top / step) + 1 }, (_, index) => index * step));
	const legend = $derived(books.toSorted((a, b) => b.active_seconds - a.active_seconds || a.book_id - b.book_id).slice(0, 6));
	const colorByBook = $derived(rankByActivity(books));
	const bookCount = $derived(books.length);
	const titleByBook = $derived(new Map(books.map((book) => [book.book_id, book.title])));
	const hoveredSegment = $derived.by(() => {
		const current = hovered;
		if (current === null) return null;
		const bucket = buckets[current.bucket];
		const book = bucket?.books.find((entry) => entry.book_id === current.book);
		return bucket && book ? { index: current.bucket, bucket, book } : null;
	});
	const chartWidth = $derived(Math.max(1, buckets.length) * 12);
	const labelIndices = $derived.by(() => {
		if (buckets.length <= 12) return new Set(buckets.map((_, index) => index));
		const every = Math.ceil(buckets.length / 7);
		return new Set(buckets.map((_, index) => index).filter((index) => index % every === 0));
	});

	function niceStep(value: number): number {
		for (const candidate of [60, 300, 900, 1800, 3600, 7200, 14400, 28800, 43200, 86400]) {
			if (value / candidate <= 4) return candidate;
		}
		return Math.ceil(value / 4 / 86400) * 86400;
	}

	function color(bookID: number): string {
		return rampColor(colorByBook.get(bookID) ?? bookCount - 1, bookCount);
	}

	function scaleLabel(bucket: TimelineBucket): string {
		if (weekly || unit === 'month') return formatDayMonth(bucket.label, locale);
		return unit === 'year' ? formatMonthShort(bucket.label, locale) : formatWeekday(bucket.label, locale);
	}

	function bucketLabel(bucket: TimelineBucket): string {
		return weekly
			? m['stats.recent.timeline.week_of']({ date: scaleLabel(bucket) })
			: scaleLabel(bucket);
	}

	function tooltipShift(index: number): string {
		if (buckets.length <= 1) return '-50%';
		if (index === 0) return '-16%';
		if (index === buckets.length - 1) return '-84%';
		return '-50%';
	}

	function axisValue(seconds: number): string {
		const { hours, minutes } = durationParts(seconds);
		if (hours > 0) return m['stats.recent.timeline.hours']({ hours });
		return m['stats.recent.timeline.minutes']({ minutes });
	}
</script>

<section class="min-w-0 border-t border-slate-200 pt-4" aria-labelledby="recent-timeline-heading">
	<div class="mb-3 flex flex-wrap items-center justify-between gap-2">
		<h3 id="recent-timeline-heading" class="text-sm font-semibold text-slate-800">{m['stats.recent.timeline.title']()}</h3>
		<div class="flex flex-wrap items-center gap-1.5" role="group" aria-label={m['stats.recent.timeline.filter']()}>
			<button type="button" class="rounded px-2 py-1 text-xs {selected === null ? 'bg-slate-800 text-white' : 'text-slate-600 hover:bg-slate-100'}"
				aria-pressed={selected === null} onclick={() => (selected = null)}>{m['stats.recent.timeline.all']()}</button>
			{#each legend as book (book.book_id)}
				<button type="button" class="flex max-w-48 items-center gap-1.5 rounded px-2 py-1 text-xs {selected === book.book_id ? 'bg-slate-100 font-medium text-slate-900' : 'text-slate-600 hover:bg-slate-100'}"
					aria-pressed={selected === book.book_id} onclick={() => (selected = selected === book.book_id ? null : book.book_id)}>
					<span class="h-2 w-2 shrink-0 rounded-sm" style:background={color(book.book_id)} aria-hidden="true"></span>
					<span class="truncate">{book.title}</span>
				</button>
			{/each}
		</div>
	</div>

	{#if !positive}
		<p class="rounded-md border border-dashed border-slate-300 bg-white p-6 text-center text-sm text-slate-600" role="status">{m['stats.recent.timeline.empty']()}</p>
	{:else}
		<div class="flex min-w-0 gap-2">
			<div class="flex h-40 flex-col justify-between pb-5 text-right text-[0.65rem] text-slate-500" aria-hidden="true">
				{#each [...ticks].reverse() as tick}<span>{axisValue(tick)}</span>{/each}
			</div>
			<div class="min-w-0 flex-1">
				<div class="relative">
					<svg class="h-40 w-full overflow-visible" viewBox={`0 0 ${chartWidth} 160`} preserveAspectRatio="none"
						role="group" aria-label={m['stats.recent.timeline.label']()}>
						{#each ticks as tick}
							<line x1="0" x2={chartWidth} y1={150 - (tick / top) * 140 + 5} y2={150 - (tick / top) * 140 + 5}
								class="stroke-slate-200" stroke-width="0.25" vector-effect="non-scaling-stroke" />
						{/each}
						{#each buckets as bucket, index (bucket.key)}
							{#each stackSegments(bucket.books) as segment (segment.book_id)}
								<rect
									x={index * 12 + 1}
									y={150 - ((segment.start + segment.percent) / 100) * 140}
									width="10"
									height={Math.max(2, (segment.percent / 100) * 140)}
									fill={color(segment.book_id)}
									class:dimmed={selected !== null && selected !== segment.book_id}
									class:raised={hovered?.bucket === index && hovered?.book === segment.book_id}
									onpointerenter={() => (hovered = { bucket: index, book: segment.book_id })}
									onpointerleave={() => (hovered = null)}
									data-book-id={segment.book_id}
									aria-hidden="true"
								/>
							{/each}
						{/each}
					</svg>
					{#if hoveredSegment}
						<div role="tooltip" class="timeline-tooltip"
							style:left={`${((hoveredSegment.index + 0.5) / buckets.length) * 100}%`}
							style:transform={`translateX(${tooltipShift(hoveredSegment.index)})`}>
							<p class="font-medium">{bucketLabel(hoveredSegment.bucket)}</p>
							<p class="mt-0.5 flex min-w-0 items-baseline gap-1.5">
								<span class="min-w-0 truncate">{titleByBook.get(hoveredSegment.book.book_id) ?? `#${hoveredSegment.book.book_id}`}</span>
								<span class="shrink-0 tabular-nums">{formatDuration(hoveredSegment.book.active_seconds)}</span>
							</p>
						</div>
					{/if}
				</div>
				<div class="relative mt-1 h-4 text-center text-[0.6rem] text-slate-500" aria-hidden="true">
					{#each buckets as bucket, index (bucket.key)}
						{#if labelIndices.has(index)}
							<span class="timeline-tick" style:left={`${((index + 0.5) / buckets.length) * 100}%`}>{scaleLabel(bucket)}</span>
						{/if}
					{/each}
				</div>
			</div>
		</div>
	{/if}
</section>

<style>
	.timeline-tooltip {
		position: absolute;
		bottom: 100%;
		z-index: 10;
		margin-bottom: 0.25rem;
		max-width: min(18rem, 80vw);
		padding: 0.375rem 0.5rem;
		border: 1px solid var(--shell-border);
		border-radius: 0.375rem;
		background: var(--shell-surface);
		color: var(--shell-text);
		font-size: 0.75rem;
		line-height: 1.25rem;
		pointer-events: none;
		box-shadow: 0 2px 6px color-mix(in srgb, var(--shell-text) 13%, transparent);
	}
	rect.raised { opacity: 0.75; }
	rect.dimmed { opacity: 0.2; }
	.timeline-tick { position: absolute; top: 0; transform: translateX(-50%); white-space: nowrap; }
</style>
