<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { displayPreferences } from '#lib/display/preferences.svelte.js';
	import { formatCalendar, formatDuration } from './api.js';
	import { colors } from './palette.js';
	import { rhythmWeeks, stackSegments } from './recent-activity.js';
	import type { RecentBook, RecentRhythm } from './recent-activity-types.js';

	interface Props {
		rhythm: RecentRhythm;
		books: readonly RecentBook[];
		from: string;
		to: string;
	}
	let { rhythm, books, from, to }: Props = $props();
	let open = $state(false);
	const locale = $derived(displayPreferences.formatLocale);
	const weeks = $derived(rhythmWeeks(rhythm.weekly, from, to));
	const maximum = $derived(Math.max(1, ...weeks.map((week) =>
		week.entries.reduce((sum, entry) => sum + entry.active_seconds, 0))));
	const colorByBook = $derived(new Map(books.map((book, index) => [book.book_id, colors[index % colors.length]])));

	function date(value: string): string {
		return formatCalendar(value, locale);
	}

	function percent(value: number | null): string {
		return value === null ? '—' : `${Math.round(value)}%`;
	}

	function sessionsPerDay(value: number | null): string {
		return value === null ? '—' : value.toFixed(1);
	}
</script>

<details class="border-t border-slate-200 pt-4" bind:open>
	<summary class="cursor-pointer text-sm font-semibold text-slate-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900">
		{m['stats.recent.rhythm.title']()}
	</summary>
	<div class="mt-4 space-y-4">
		<dl class="grid grid-cols-2 gap-x-5 gap-y-3 text-sm sm:grid-cols-5">
			<div><dd class="font-medium text-slate-900">{formatDuration(rhythm.avg_session_seconds)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.rhythm.average']()}</dt></div>
			<div><dd class="font-medium text-slate-900">{formatDuration(rhythm.longest_session_seconds)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.rhythm.longest']()}</dt></div>
			<div><dd class="font-medium text-slate-900">{sessionsPerDay(rhythm.sessions_per_active_day)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.rhythm.per_day']()}</dt></div>
			<div><dd class="font-medium text-slate-900">{rhythm.most_read_day ? m['stats.recent.rhythm.most_read_value']({ date: date(rhythm.most_read_day.date), duration: formatDuration(rhythm.most_read_day.active_seconds) }) : '—'}</dd><dt class="text-xs text-slate-500">{m['stats.recent.rhythm.most_read']()}</dt></div>
			<div><dd class="font-medium text-slate-900">{rhythm.focus_percent === null ? '—' : m['stats.recent.rhythm.focus_value']({ percent: Math.round(rhythm.focus_percent) })}</dd><dt class="text-xs text-slate-500">{m['stats.recent.rhythm.focus']()}</dt></div>
		</dl>

		<div>
			<p class="mb-2 text-xs text-slate-500">{m['stats.recent.rhythm.weekly']()}</p>
			<div class="flex h-24 items-end gap-1" role="img" aria-label={m['stats.recent.rhythm.weekly']()}>
				{#each weeks as week (week.week_start)}
					{@const total = week.entries.reduce((sum, entry) => sum + entry.active_seconds, 0)}
					<div class="flex h-full min-w-0 flex-1 flex-col justify-end" title={`${date(week.week_start)}: ${formatDuration(total)}`}>
						<div class="flex min-h-0 w-full flex-col-reverse">
							{#each stackSegments(week.entries) as segment (segment.book_id)}
								<div style:height={`${segment.active_seconds / maximum * 96}px`} style:background={colorByBook.get(segment.book_id) ?? colors[0]}></div>
							{/each}
						</div>
						<span class="mt-1 truncate text-center text-[0.6rem] text-slate-500" aria-hidden="true">{date(week.week_start)}</span>
					</div>
				{/each}
			</div>
		</div>
	</div>
</details>
