<script lang="ts">
	import { onDestroy, onMount, tick } from 'svelte';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { X } from '@lucide/svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { api } from '#lib/api/client.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { translate } from '#lib/paging/translate.js';
	import BookCover from '#lib/bookview/BookCover.svelte';
	import RecentTimeline from './RecentTimeline.svelte';
	import { formatCalendar, formatDuration, localDateString, statsErrorKey } from './api.js';
	import { displayPreferences, loadDisplaySettings } from '#lib/display/preferences.svelte.js';
	import {
		formatDeltaPercent, formatPercent, formatProgressPerHour, progressPoints,
		relativeLastRead, weekDeltaPercent
	} from './recent-activity.js';
	import type { RecentBook, RecentBookResponse } from './recent-activity-types.js';
	import type { PeriodUnit } from './periods.js';

	interface Props {
		book: RecentBook;
		unit: PeriodUnit;
		anchor: string;
		onclose: () => void;
	}
	let { book, unit, anchor, onclose }: Props = $props();
	const timeZone = $derived(displayPreferences.timeZone);
	const dateLocale = $derived(getLocale());
	/** Real today in the viewer zone, so historical periods never label an old session "Today". */
	const today = $derived(localDateString(new Date(), timeZone));
	let data = $state<RecentBookResponse | null>(null);
	let error = $state<unknown>(null);
	let loading = $state(true);
	let closeButton: HTMLButtonElement;
	let controller: AbortController | null = null;
	let destroyed = false;
	const points = $derived(data ? progressPoints(data.progress, data.from, data.to, 320, 100) : []);
	const weekDelta = $derived(data ? weekDeltaPercent(data.weekly) : null);
	const timelineDaily = $derived(data ? data.weekly.map((week) => ({
		date: week.week_start, active_seconds: week.active_seconds, session_count: week.session_count,
		books: week.active_seconds > 0 ? [{ book_id: data!.book_id, active_seconds: week.active_seconds }] : []
	})) : []);
	const timelineBook = $derived(data ? [{
		book_id: data.book_id, title: data.title, authors: data.authors, cover_url: data.cover_url,
		last_read: data.last_read ?? data.to, last_session_at: data.last_session_at ?? 0,
		active_seconds: data.active_seconds, session_count: data.session_count, pages_turned: null,
		progress_start: null, progress_end: null, latest_percentage: data.latest_percentage,
		started_at: null
	}] : []);

	onMount(() => {
		void load();
		void tick().then(() => closeButton?.focus());
		const keydown = (event: KeyboardEvent) => {
			if (event.key === 'Escape') {
				event.preventDefault();
				onclose();
			}
		};
		window.addEventListener('keydown', keydown);
		return () => window.removeEventListener('keydown', keydown);
	});
	onDestroy(() => {
		destroyed = true;
		controller?.abort();
	});

	async function load() {
		await loadDisplaySettings();
		controller?.abort();
		const current = new AbortController();
		controller = current;
		loading = true;
		error = null;
		try {
			const query = new URLSearchParams({
				book_id: String(book.book_id), unit, anchor, timezone: timeZone
			});
			const response = await api.request<RecentBookResponse>(`/stats/reading/recent/book?${query}`, {
				signal: current.signal, cache: 'no-store'
			});
			if (destroyed || current.signal.aborted) return;
			if (response.book_id !== book.book_id || response.unit !== unit || response.anchor !== anchor
				|| response.timezone !== timeZone) {
				throw new Error('Book comparison returned a different book, period, or timezone.');
			}
			data = response;
		} catch (caught) {
			if (destroyed || current.signal.aborted) return;
			console.error('Could not load recent book comparison', caught);
			error = caught;
		} finally {
			if (controller === current) {
				controller = null;
				loading = false;
			}
		}
	}

	function lastReadLabel(): string {
		if (!data?.last_read) return m['stats.recent.book.never']();
		const value = relativeLastRead(data.last_read, today);
		switch (value.kind) {
			case 'today': return m['stats.recent.today']();
			case 'yesterday': return m['stats.recent.yesterday']();
			case 'days': return m['stats.recent.days_ago']({ days: value.days });
			default: return formatCalendar(value.date, dateLocale);
		}
	}

	function dateLabel(value: string): string {
		return formatCalendar(value, dateLocale);
	}

	function averageSeconds(): number {
		if (!data || data.session_count <= 0) return 0;
		return Math.round(data.active_seconds / data.session_count);
	}

</script>

<div class="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-6" role="presentation">
	<button type="button" class="absolute inset-0 cursor-default bg-slate-900/40" aria-label={m['stats.recent.book.dismiss']()} onclick={onclose} tabindex="-1"></button>
	<div class="relative max-h-[92vh] w-full max-w-3xl overflow-y-auto rounded-lg bg-white shadow-xl"
		role="dialog" aria-modal="true" aria-labelledby="recent-book-heading">
		<header class="sticky top-0 z-10 flex items-start gap-3 border-b border-slate-200 bg-white px-4 py-3 sm:px-5">
			<div class="recent-cover w-10 shrink-0">
				<BookCover id={book.book_id} title={book.title} coverUrl={book.cover_url} size="xs" />
			</div>
			<div class="min-w-0 flex-1">
				<h2 id="recent-book-heading" class="truncate text-base font-semibold text-slate-900">
					<a class="underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900" href={`/books/${book.book_id}`}>{book.title}</a>
				</h2>
				<p class="truncate text-xs text-slate-500">{book.authors.join(', ') || m['stats.recent.unknown_author']()}</p>
				{#if data?.latest_percentage != null}
					<p class="mt-0.5 text-xs text-slate-600">{m['stats.recent.book.latest']({ percent: formatPercent(data.latest_percentage) })}</p>
				{/if}
			</div>
			<button bind:this={closeButton} type="button" class="rounded-md p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
				aria-label={m['stats.recent.book.close']()} onclick={onclose}>
				<X class="h-4 w-4" aria-hidden="true" />
			</button>
		</header>

		<div class="space-y-5 p-4 sm:p-5">
			{#if loading}
				<p class="text-sm text-slate-600" role="status">{m['stats.loading']()}</p>
			{:else if error}
				<div class="space-y-2 text-sm text-red-800" role="alert">
					<p>{translate(statsErrorKey(error))}</p>
					{#if requestErrorKind(error) === 'unauthorized'}
						<a class="underline" href="/login">{m['stats.sign_in']()}</a>
					{:else}
						<button type="button" class="underline" onclick={() => void load()}>{m['stats.retry']()}</button>
					{/if}
				</div>
			{:else if data}
				<dl class="grid grid-cols-2 gap-x-5 gap-y-3 text-sm sm:grid-cols-4">
					<div><dd class="font-medium text-slate-900">{formatDuration(data.active_seconds)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.time']()}</dt></div>
					<div><dd class="font-medium text-slate-900">{data.session_count}</dd><dt class="text-xs text-slate-500">{m['stats.recent.sessions']()}</dt></div>
					<div><dd class="font-medium text-slate-900">{formatDuration(averageSeconds())}</dd><dt class="text-xs text-slate-500">{m['stats.recent.book.average']()}</dt></div>
					<div><dd class="font-medium text-slate-900">{lastReadLabel()}</dd><dt class="text-xs text-slate-500">{m['stats.recent.book.last_session']()}</dt></div>
					<div><dd class="font-medium text-slate-900">{data.progress_per_hour === null ? '—' : m['stats.recent.book.per_hour_value']({ value: formatProgressPerHour(data.progress_per_hour) })}</dd><dt class="text-xs text-slate-500">{m['stats.recent.book.per_hour']()}</dt></div>
					<div><dd class="font-medium text-slate-900">{data.latest_percentage === null ? '—' : formatPercent(data.latest_percentage)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.book.position']()}</dt></div>
				</dl>

				<section class="border-t border-slate-200 pt-4" aria-labelledby="recent-book-weeks">
					<div class="mb-2 flex flex-wrap items-center justify-between gap-2">
						<h3 id="recent-book-weeks" class="text-sm font-semibold text-slate-800">{m['stats.recent.book.weekly']()}</h3>
						<p class="text-xs text-slate-600">
							{#if weekDelta === null}
								{m['stats.recent.book.no_week_baseline']()}
							{:else}
								<strong class="font-medium text-slate-900">{formatDeltaPercent(weekDelta)}</strong>
								{m['stats.recent.book.week_delta']()}
							{/if}
						</p>
					</div>
					<RecentTimeline daily={timelineDaily} books={timelineBook} unit={unit} weekly={true} />
				</section>

				<section class="border-t border-slate-200 pt-4" aria-labelledby="recent-book-progress">
					<div class="mb-2 flex flex-wrap items-center justify-between gap-2">
						<h3 id="recent-book-progress" class="text-sm font-semibold text-slate-800">{m['stats.recent.book.progress']()}</h3>
						{#if data.latest_percentage !== null}
							<p class="text-xs text-slate-600">{m['stats.recent.book.chart_current']({ percent: formatPercent(data.latest_percentage) })}</p>
						{/if}
					</div>
					{#if points.length === 0}
						<p class="text-sm text-slate-500">{m['stats.recent.book.no_progress']()}</p>
					{:else}
						<svg class="h-40 w-full" viewBox="0 0 320 120" preserveAspectRatio="none" role="img"
							aria-label={m['stats.recent.book.progress_label']()}>
							{#each [0, 25, 50, 75, 100] as tick}
								<line x1="0" x2="320" y1={100 - tick} y2={100 - tick} class="stroke-slate-200" stroke-width="0.5" vector-effect="non-scaling-stroke" />
							{/each}
							<polyline fill="none" stroke-width="2" vector-effect="non-scaling-stroke" class="progress-line"
								points={points.map((point) => `${point.x},${point.y}`).join(' ')} />
							{#each points as point (point.recorded_on)}
								<circle cx={point.x} cy={point.y} r="2.5" vector-effect="non-scaling-stroke" class="progress-point">
									<title>{dateLabel(point.recorded_on)}: {formatPercent(point.percentage)}</title>
								</circle>
							{/each}
						</svg>
						<div class="flex justify-between text-[0.65rem] text-slate-500"><span>{dateLabel(data.from)}</span><span>{dateLabel(data.to)}</span></div>
					{/if}
				</section>

				{#if data.estimated_completion_on}
					<p class="border-t border-slate-200 pt-3 text-sm text-slate-600">
						<strong class="font-medium text-slate-900">{m['stats.recent.book.estimate']()}</strong>
						{dateLabel(data.estimated_completion_on)}
						<span class="block text-xs text-slate-500">{m['stats.recent.book.estimate_explanation']()}</span>
					</p>
				{/if}
			{/if}
		</div>
	</div>
</div>

<style>
	.progress-line { fill: none; stroke: var(--chart-accent); }
	.progress-point { fill: var(--chart-accent); }
</style>
