<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { api } from '#lib/api/client.js';
	import { translate } from '#lib/paging/translate.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { statsErrorKey } from './api.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { displayPreferences } from '#lib/display/preferences.svelte.js';
	import type { SectionResponse } from './recent-activity-types.js';
	import RecentStatsBar, { type RecentSelection } from './RecentStatsBar.svelte';
	import RecentCoverGallery from './RecentCoverGallery.svelte';
	import RecentTimeline from './RecentTimeline.svelte';
	import ReadingHabits from './ReadingHabits.svelte';
	import YearSelect from './YearSelect.svelte';

	type LoadState =
		| { status: 'loading' }
		| { status: 'ready'; data: SectionResponse }
		| { status: 'error'; error: unknown };

	const now = new Date();
	let year = $state<number>(now.getFullYear());
	let month = $state<number>(now.getMonth() + 1);
	let result = $state<LoadState>({ status: 'loading' });
	/** True while a new span loads over already-rendered data, so the body dims instead of collapsing. */
	let pending = $state(false);
	let selectedBookID = $state<number | null>(null);
	let controller: AbortController | null = null;
	let generation = 0;
	let destroyed = false;
	const focusRing = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900';
	const dateLocale = $derived(getLocale());
	const timeZone = $derived(displayPreferences.timeZone);
	const months = $derived(Array.from({ length: 12 }, (_, index) =>
		new Intl.DateTimeFormat(dateLocale, { month: 'short', timeZone: 'UTC' }).format(new Date(Date.UTC(2024, index, 1)))));
	const periodLabel = $derived(month === 0
		? String(year)
		: `${new Intl.DateTimeFormat(dateLocale, { month: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(2024, month - 1, 1)))} ${year}`);

	onMount(() => {
		const current = currentCalendar(new Date(), timeZone);
		year = current.year;
		month = current.month;
		void load(year, month);
	});
	onDestroy(() => {
		destroyed = true;
		generation++;
		controller?.abort();
	});

	/** Current year and month in the display zone, so a cold cache cannot pick the wrong span. */
	function currentCalendar(instant: Date, zone: string): { year: number; month: number } {
		try {
			const parts = new Intl.DateTimeFormat('en-US', {
				timeZone: zone, year: 'numeric', month: 'numeric'
			}).formatToParts(instant);
			const value = (type: Intl.DateTimeFormatPartTypes) => Number(parts.find((part) => part.type === type)?.value);
			const currentYear = value('year');
			const currentMonth = value('month');
			if (Number.isInteger(currentYear) && currentYear > 0 && Number.isInteger(currentMonth) && currentMonth >= 1 && currentMonth <= 12) {
				return { year: currentYear, month: currentMonth };
			}
		} catch {
			// Fall back to the browser's local calendar fields.
		}
		return { year: instant.getFullYear(), month: instant.getMonth() + 1 };
	}

	async function load(year: number, month: number) {
		controller?.abort();
		const current = new AbortController();
		controller = current;
		const version = ++generation;
		pending = true;
		// Keep the previous span on screen while the next one loads; only a cold load shows the loading text.
		if (result.status !== 'ready') result = { status: 'loading' };
		try {
			const query = new URLSearchParams({
				year: String(year).padStart(4, '0'), month: String(month), timezone: timeZone
			});
			const data = await api.request<SectionResponse>(`/stats/reading/section?${query}`, {
				signal: current.signal, cache: 'no-store'
			});
			if (current.signal.aborted || destroyed || version !== generation) return;
			if (data.year !== year || data.month !== month || data.timezone !== timeZone) {
				throw new Error('Reading section returned a different year, month, or timezone.');
			}
			result = { status: 'ready', data };
			selectedBookID = null;
		} catch (error) {
			if (current.signal.aborted || destroyed || version !== generation) return;
			console.error('Could not load reading section', error);
			result = { status: 'error', error };
		} finally {
			if (version === generation) pending = false;
			if (controller === current) controller = null;
		}
	}

	function changeYearMonth(nextYear: number, nextMonth: number) {
		if (nextYear === year && nextMonth === month) return;
		year = nextYear;
		month = nextMonth;
		void load(nextYear, nextMonth);
	}

	function retry() {
		void load(year, month);
	}

	function selection(data: SectionResponse): RecentSelection {
		if (selectedBookID === null) {
			return {
				...data.summary,
				previous_active_seconds: data.summary.previous.active_seconds
			};
		}
		const book = data.books.find((item) => item.book_id === selectedBookID);
		if (!book) {
			return {
				active_seconds: 0, books: 1, session_count: 0, active_days: 0,
				avg_active_day_seconds: 0,
				previous_active_seconds: null
			};
		}
		return {
			active_seconds: book.active_seconds,
			books: 1,
			session_count: book.session_count,
			active_days: book.active_days,
			avg_active_day_seconds: book.active_days > 0
				? Math.floor(book.active_seconds / book.active_days) : 0,
			previous_active_seconds: book.previous_active_seconds
		};
	}
</script>

<section id="recent" class="card min-w-0" aria-labelledby="recent-heading" aria-busy={result.status === 'loading' || pending}>
	<header class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-4">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1">
			<h2 id="recent-heading" class="text-base font-semibold text-slate-900">{m['stats.recent.title']()}</h2>
			<p class="text-xs text-slate-500">{periodLabel}</p>
		</div>
		<div class="flex items-center gap-2">
			<YearSelect {year} onchange={(value) => { if (value !== 'all' && value !== year) void changeYearMonth(value, month); }} />
			<label class="sr-only" for="reading-section-month">{m['stats.reading.month']()}</label>
			<select id="reading-section-month" class="rounded-md border border-slate-300 bg-white px-2 py-1.5 text-sm text-slate-700 {focusRing}"
				value={month} onchange={(event) => void changeYearMonth(year, Number(event.currentTarget.value))}>
				<option value={0}>{m['stats.reading.all_months']()}</option>
				{#each months as name, index}
					<option value={index + 1}>{name}</option>
				{/each}
			</select>
		</div>
	</header>

	{#if result.status === 'loading'}
		<p use:showLoadingAfterDelay class="p-5 text-sm text-slate-600" role="status">{m['stats.loading']()}</p>
	{:else if result.status === 'error'}
		<AppMessage kind="error" class="m-5">
			<div class="min-w-0 flex-1 space-y-2">
				<p>{translate(statsErrorKey(result.error))}</p>
				{#if requestErrorKind(result.error) === 'unauthorized'}
					<a class="underline {focusRing}" href="/login">{m['stats.sign_in']()}</a>
				{:else}
					<button type="button" class="underline {focusRing}" onclick={retry}>{m['stats.retry']()}</button>
				{/if}
			</div>
		</AppMessage>
	{:else}
		{@const data = result.data}
		<div class="space-y-4 p-4 transition-opacity duration-150 sm:p-5" class:opacity-60={pending}>
			<RecentStatsBar selection={selection(data)} />
			<RecentCoverGallery books={data.books} {selectedBookID} onselect={(id) => (selectedBookID = id)} />
			<div class="border-t border-slate-200 pt-4">
				<RecentTimeline daily={data.daily} byMonth={month === 0} {selectedBookID} />
			</div>
			<div class="grid grid-cols-1 gap-4 border-t border-slate-200 pt-4 md:grid-cols-2 md:gap-0">
				<div class="min-w-0">
					<h3 class="mb-3 text-sm font-semibold text-slate-900">{m['stats.reading.weekdays']()}</h3>
					<ReadingHabits mode="weekdays" values={data.weekdays} />
				</div>
				<div class="min-w-0 border-t border-slate-200 pt-4 md:border-l md:border-t-0 md:pt-0 md:pl-4">
					<h3 class="mb-3 text-sm font-semibold text-slate-900">{m['stats.reading.hours_label']()}</h3>
					<ReadingHabits mode="hours" values={data.hours} />
				</div>
			</div>
		</div>
	{/if}
</section>
