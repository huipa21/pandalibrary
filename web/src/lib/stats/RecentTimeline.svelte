<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { durationParts, formatCalendar, formatDuration } from './api.js';
	import { rampColor, rankByActivity } from './chart-colors.js';
	import { stackSegments, weeklyBuckets, type TimelineBucket } from './recent-activity.js';
	import type { RecentBook, RecentDaily } from './recent-activity-types.js';

	interface Props {
		daily: readonly RecentDaily[];
		books: readonly RecentBook[];
		weekly: boolean;
	}
	let { daily, books, weekly }: Props = $props();
	let selected = $state<number | null>(null);
	let active = $state<number | null>(null);
	const locale = $derived(getLocale());
	const buckets = $derived(weeklyBuckets(daily, weekly));
	const positive = $derived(buckets.some((bucket) => bucket.active_seconds > 0));
	const maximum = $derived(Math.max(0, ...buckets.map((bucket) => bucket.active_seconds)));
	const step = $derived(niceStep(maximum));
	const top = $derived(step * Math.max(1, Math.ceil(maximum / step)));
	const ticks = $derived(Array.from({ length: Math.floor(top / step) + 1 }, (_, index) => index * step));
	const legend = $derived(books.toSorted((a, b) => b.active_seconds - a.active_seconds || a.book_id - b.book_id).slice(0, 6));
	const colorByBook = $derived(rankByActivity(books));
	const bookCount = $derived(books.length);
	const titleByBook = $derived(new Map(books.map((book) => [book.book_id, book.title])));
	const activeBucket = $derived(active === null ? null : buckets[active] ?? null);
	const chartWidth = $derived(Math.max(1, buckets.length) * 12);
	const labelIndices = $derived.by(() => {
		if (buckets.length <= 7) return new Set(buckets.map((_, index) => index));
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

	function bucketDate(bucket: TimelineBucket): string {
		return formatCalendar(bucket.label, locale);
	}

	function bucketLabel(bucket: TimelineBucket): string {
		return weekly
			? m['stats.recent.timeline.week_of']({ date: bucketDate(bucket) })
			: bucketDate(bucket);
	}

	function detail(bucket: TimelineBucket): string {
		const entries = bucket.books.map((book) =>
			`${titleByBook.get(book.book_id) ?? `#${book.book_id}`}: ${formatDuration(book.active_seconds)}`);
		return [bucketLabel(bucket), ...entries, m['stats.recent.timeline.total']({ duration: formatDuration(bucket.active_seconds) })].join('. ');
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
				<svg class="h-40 w-full overflow-visible" viewBox={`0 0 ${chartWidth} 160`} preserveAspectRatio="none"
					role="group" aria-label={m['stats.recent.timeline.label']()}>
					{#each ticks as tick}
						<line x1="0" x2={chartWidth} y1={150 - (tick / top) * 140 + 5} y2={150 - (tick / top) * 140 + 5}
							class="stroke-slate-200" stroke-width="0.25" vector-effect="non-scaling-stroke" />
					{/each}
					{#each buckets as bucket, index (bucket.key)}
						{@const segments = stackSegments(bucket.books)}
						<g>
							<rect x={index * 12 + 0.5} y="0" width="11" height="150" fill="transparent"
								tabindex="0" role="button" aria-label={detail(bucket)}
								onpointerenter={() => (active = index)} onpointerleave={() => (active = null)}
								onfocus={() => (active = index)} onblur={() => (active = null)}
								onclick={() => (active = active === index ? null : index)}
								onkeydown={(event) => {
									if (event.key === 'Enter' || event.key === ' ') {
										event.preventDefault();
										active = active === index ? null : index;
									}
								}} />
							{#each segments as segment}
								<rect
									x={index * 12 + 2}
									y={150 - ((segment.start + segment.percent) / 100) * 140}
									width="8"
									height={Math.max(0.35, (segment.percent / 100) * 140)}
									fill={color(segment.book_id)}
									class:dimmed={selected !== null && selected !== segment.book_id}
									data-book-id={segment.book_id}
								/>
							{/each}
						</g>
					{/each}
				</svg>
				<div class="mt-1 grid text-center text-[0.6rem] text-slate-500" style:grid-template-columns={`repeat(${buckets.length}, minmax(0, 1fr))`} aria-hidden="true">
					{#each buckets as bucket, index (bucket.key)}
						<span class="overflow-hidden whitespace-nowrap">{labelIndices.has(index) ? bucketDate(bucket) : ''}</span>
					{/each}
				</div>
			</div>
		</div>
		<div class="min-h-10 pt-2" aria-live="polite">
			{#if activeBucket}
				<div class="rounded-md bg-slate-50 px-3 py-2 text-xs text-slate-600" role="tooltip">
					<p class="font-medium text-slate-800">{bucketLabel(activeBucket)} · {formatDuration(activeBucket.active_seconds)}</p>
					<ul class="mt-1 flex flex-wrap gap-x-3 gap-y-1">
						{#each activeBucket.books as book (book.book_id)}
							<li>{titleByBook.get(book.book_id) ?? `#${book.book_id}`} {formatDuration(book.active_seconds)}</li>
						{/each}
					</ul>
				</div>
			{/if}
		</div>
	{/if}
</section>

<style>
	rect.dimmed { opacity: 0.2; }
	rect[role='button']:focus-visible { stroke: var(--shell-active); stroke-width: 1; vector-effect: non-scaling-stroke; outline: none; }
</style>
