<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import Icon from '../Icon.svelte';
	import StatusIcon from '../StatusIcon.svelte';
	import { formatDate, formatDuration, formatPercent, formatRelative } from '../format.js';
	import type { DayRecord, ReadingSummary } from '../log-api.js';
	import { isCompletedStatus, readStatusLabel, statusTone, type UserBook } from '../user-book.js';
	import ProgressRing from '../ProgressRing.svelte';
	import AddSessionDialog from './AddSessionDialog.svelte';
	import { formatDisplayDate } from '#lib/display/preferences.svelte.js';

	interface Props {
		bookId: number;
		summary: ReadingSummary;
		userBook: UserBook | null;
	}

	let { bookId, summary, userBook }: Props = $props();
	let dialogOpen = $state(false);
	const locale = $derived(getLocale());
	const progress = $derived(Math.min(1, Math.max(0, summary.progress)));
	const status = $derived(userBook?.status ?? 'unread');
	const stats = $derived([
		{ label: m['bv8.total_time'](), value: formatDuration(summary.total_seconds) },
		{ label: m['bv8.sessions'](), value: new Intl.NumberFormat(locale).format(summary.sessions) },
		{ label: m['bv8.average_session'](), value: formatDuration(summary.average_seconds) },
		{ label: m['bv8.active_days'](), value: new Intl.NumberFormat(locale).format(summary.active_days) },
		{ label: m['bv8.last_read'](), value: summary.last_read_at ? formatRelative(summary.last_read_at, new Date(), locale) : m['bv8.not_set']() },
		{ label: m['bv8.started'](), value: userBook?.started_at ? formatDate(userBook.started_at, locale) : m['bv8.not_set']() },
		{ label: m['bv8.finished'](), value: userBook?.finished_at ? formatDate(userBook.finished_at, locale) : m['bv8.not_set']() },
		{ label: m['bv8.reading_pace'](), value: summary.pace_percent_per_hour === null
			? m['bv8.no_data']()
			: m['bv8.pace_value']({ pace: new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(summary.pace_percent_per_hour) }) }
	]);

	function record(value: DayRecord | null): string {
		return value
			? m['bv8.record_date']({ duration: formatDuration(value.seconds), date: formatDisplayDate(value.date) })
			: m['bv8.no_data']();
	}

	const records = $derived([
		{ label: m['bv8.longest_session'](), value: record(summary.records.longest_session) },
		{ label: m['bv8.best_day'](), value: record(summary.records.best_day) },
		{ label: m['bv8.longest_streak'](), value: summary.records.longest_streak_days === 1
			? m['bv8.streak_days_one']()
			: m['bv8.streak_days']({ days: summary.records.longest_streak_days }) }
	]);
</script>

<section class="min-w-0 card p-5 sm:p-6" aria-labelledby="bv8-summary-heading">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<h2 id="bv8-summary-heading" class="text-xs font-semibold uppercase tracking-wider text-slate-500">{m['bv8.summary']()}</h2>
		<button type="button" class="inline-flex items-center justify-center gap-1.5 rounded-lg bg-emerald-700 px-3 py-2 text-xs font-semibold text-white hover:bg-emerald-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-700"
			aria-haspopup="dialog" onclick={() => (dialogOpen = true)}>
			<Icon name="plus" class="size-4" /> {m['bv8.add_session']()}
		</button>
	</div>
	<div class="mt-5 grid gap-5 lg:grid-cols-[9rem_minmax(0,1fr)]">
		<div class="flex flex-col items-center gap-3 text-center">
			<ProgressRing fraction={progress} size="lg" {locale} label={m['bv8.progress']({ percent: formatPercent(progress, locale) })} />
			<span class="inline-flex items-center gap-2 rounded-full border border-slate-300 bg-white px-3 py-1.5 text-sm font-medium text-slate-700" aria-label={m['bv3.status_menu_current']({ status: readStatusLabel(status) })}>
				<StatusIcon {status} class={`size-5 shrink-0 ${statusTone(status).text}`} />
				<span>{readStatusLabel(status)}</span>
			</span>
			{#if isCompletedStatus(userBook?.status)}
				<p class="text-sm text-slate-500">{m['bv8.read_completed']()}</p>
			{:else if summary.estimated_seconds_left !== null}
				<p class="text-sm text-slate-500">{m['bv8.estimate']({ duration: formatDuration(summary.estimated_seconds_left) })}</p>
			{/if}
		</div>
		<dl class="grid content-start gap-4 grid-cols-2 lg:grid-cols-4">
			{#each stats as stat (stat.label)}
				<div class="min-w-0">
					<dt class="text-xs text-slate-500">{stat.label}</dt>
					<dd class="mt-1 truncate text-sm font-semibold text-slate-800" title={stat.value}>{stat.value}</dd>
				</div>
			{/each}
		</dl>
	</div>
	<div class="mt-6 border-t border-slate-100 pt-5">
		<h3 id="bv8-records-heading" class="text-xs font-semibold uppercase tracking-wider text-slate-500">{m['bv8.records']()}</h3>
		<dl class="mt-4 grid gap-4 sm:grid-cols-3">
			{#each records as row (row.label)}
				<div class="min-w-0">
					<dt class="text-xs text-slate-500">{row.label}</dt>
					<dd class="mt-1 text-sm font-medium text-slate-800">{row.value}</dd>
				</div>
			{/each}
		</dl>
	</div>
</section>

<AddSessionDialog open={dialogOpen} {bookId} onclose={() => (dialogOpen = false)} />
