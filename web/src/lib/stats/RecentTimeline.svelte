<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { durationParts, formatDayMonth, formatDuration, formatMonthShort, formatWeekday } from './api.js';
	import type { PeriodUnit } from './periods.js';
	import { timelineBuckets, type TimelineBucket } from './recent-activity.js';
	import type { RecentDaily } from './recent-activity-types.js';

	interface Props {
		daily: readonly RecentDaily[];
		unit: PeriodUnit;
		selectedBookID: number | null;
	}
	let { daily, unit, selectedBookID }: Props = $props();
	const locale = $derived(getLocale());
	const buckets = $derived(timelineBuckets(daily, unit === 'year' ? 'month' : 'day'));
	const positive = $derived(buckets.some((bucket) => bucket.active_seconds > 0));
	const maximum = $derived(Math.max(0, ...buckets.map((bucket) => bucket.active_seconds)));
	const step = $derived(niceStep(maximum));
	const top = $derived(step * Math.max(1, Math.ceil(maximum / step)));
	const ticks = $derived(Array.from({ length: Math.floor(top / step) + 1 }, (_, index) => index * step));
	const chartWidth = $derived(Math.max(1, buckets.length) * 12);
	const labelIndices = $derived.by(() => {
		if (buckets.length <= 12) return new Set(buckets.map((_, index) => index));
		const every = Math.ceil(buckets.length / 7);
		return new Set(buckets.map((_, index) => index).filter((index) => index % every === 0));
	});
	let hovered = $state<number | null>(null);
	const hoveredBucket = $derived(hovered === null ? null : buckets[hovered]);

	function niceStep(value: number): number {
		for (const candidate of [60, 300, 900, 1800, 3600, 7200, 14400, 28800, 43200, 86400]) {
			if (value / candidate <= 4) return candidate;
		}
		return Math.ceil(value / 4 / 86400) * 86400;
	}

	function scaleLabel(bucket: TimelineBucket): string {
		if (unit === 'month') return formatDayMonth(bucket.label, locale);
		return unit === 'year' ? formatMonthShort(bucket.label, locale) : formatWeekday(bucket.label, locale);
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

	function focusedSeconds(bucket: TimelineBucket): number {
		if (selectedBookID === null) return bucket.active_seconds;
		return bucket.books.find((entry) => entry.book_id === selectedBookID)?.active_seconds ?? 0;
	}
</script>

<section class="min-w-0" aria-labelledby="recent-timeline-heading">
	<h3 id="recent-timeline-heading" class="mb-3 text-sm font-semibold text-slate-800">{m['stats.recent.timeline.title']()}</h3>
	{#if !positive}
		<p class="rounded-md border border-dashed border-slate-300 bg-slate-50 p-6 text-center text-sm text-slate-600" role="status">{m['stats.recent.timeline.empty']()}</p>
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
							{@const focus = focusedSeconds(bucket)}
							{@const total = bucket.active_seconds}
							{#if total > 0 && top > 0}
								<rect x={index * 12 + 1} y={150 - (focus / top) * 140} width="10" height={(focus / top) * 140}
									fill="var(--chart-accent)" data-book-id={selectedBookID ?? 'all'} aria-hidden="true" />
								{#if selectedBookID !== null && total > focus}
									<rect x={index * 12 + 1} y={150 - (total / top) * 140} width="10" height={((total - focus) / top) * 140}
										fill="var(--chart-level-1)" data-book-id="others" aria-hidden="true" />
								{/if}
							{/if}
							<rect x={index * 12 + 1} y="5" width="10" height="145" fill="transparent"
								onpointerenter={() => (hovered = index)} onpointerleave={() => (hovered = null)} aria-hidden="true" />
						{/each}
					</svg>
					{#if hoveredBucket && hovered !== null}
						{@const focus = focusedSeconds(hoveredBucket)}
						<div role="tooltip" class="timeline-tooltip"
							style:left={`${((hovered + 0.5) / buckets.length) * 100}%`}
							style:transform={`translateX(${tooltipShift(hovered)})`}>
							<p class="font-medium">{scaleLabel(hoveredBucket)}</p>
							<p class="tabular-nums">{formatDuration(hoveredBucket.active_seconds)}</p>
							{#if selectedBookID !== null}
								<p class="tabular-nums">{m['stats.recent.timeline.focus']()}: {formatDuration(focus)}</p>
								<p class="tabular-nums">{m['stats.recent.timeline.others']()}: {formatDuration(hoveredBucket.active_seconds - focus)}</p>
							{/if}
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
	.timeline-tick { position: absolute; top: 0; transform: translateX(-50%); white-space: nowrap; }
</style>
