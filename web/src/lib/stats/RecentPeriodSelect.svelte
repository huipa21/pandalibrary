<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { displayPreferences } from '#lib/display/preferences.svelte.js';
	import { filterControlClass } from '#lib/catalog/filter-styles.js';
	import Calendar from '@lucide/svelte/icons/calendar';
	import CalendarDays from '@lucide/svelte/icons/calendar-days';
	import CalendarRange from '@lucide/svelte/icons/calendar-range';
	import YearSelect from './YearSelect.svelte';
	import {
		PERIOD_UNITS,
		buildMonthOptions,
		buildWeekOptions,
		currentPeriod,
		type Period,
		type PeriodUnit
	} from './periods.js';

	let {
		unit,
		anchor,
		onchange
	}: {
		unit: PeriodUnit;
		anchor: string;
		onchange: (period: Period) => void;
	} = $props();

	const id = $props.id();
	const focusRing = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900';
	/** Fixed width keeps the header from reflowing when the anchor label length changes per unit. */
	const anchorWidth = 'w-44';
	const timeZone = $derived(displayPreferences.timeZone);
	const locale = $derived(getLocale());
	const options = $derived(
		unit === 'week'
			? buildWeekOptions(new Date(), timeZone, locale)
			: unit === 'month'
				? buildMonthOptions(new Date(), timeZone, locale)
				: []
	);
	const year = $derived(Number(anchor.slice(0, 4)));

	function unitLabel(value: PeriodUnit): string {
		switch (value) {
			case 'week':
				return m['stats.recent.unit.week']();
			case 'month':
				return m['stats.recent.unit.month']();
			default:
				return m['stats.recent.unit.year']();
		}
	}

	/** Cycles Week → Month → Year so one icon button replaces the unit dropdown. */
	function cycleUnit() {
		const next = PERIOD_UNITS[(PERIOD_UNITS.indexOf(unit) + 1) % PERIOD_UNITS.length];
		onchange(currentPeriod(next, new Date(), timeZone));
	}
</script>

{#snippet unitIcon(value: PeriodUnit)}
	{#if value === 'week'}
		<CalendarRange size={16} strokeWidth={1.75} aria-hidden="true" />
	{:else if value === 'month'}
		<CalendarDays size={16} strokeWidth={1.75} aria-hidden="true" />
	{:else}
		<Calendar size={16} strokeWidth={1.75} aria-hidden="true" />
	{/if}
{/snippet}

<div class="flex flex-wrap items-center gap-2">
	<button
		type="button"
		class="control-button control-square {focusRing}"
		aria-label={`${m['stats.recent.unit']()}: ${unitLabel(unit)}`}
		title={`${m['stats.recent.unit']()}: ${unitLabel(unit)}`}
		data-recent-unit={unit}
		onclick={cycleUnit}
	>
		{@render unitIcon(unit)}
	</button>

	{#if unit === 'year'}
		<YearSelect
			{year}
			label={m['stats.recent.period.select']()}
			class="{focusRing} {anchorWidth}"
			onchange={(value) => {
				if (value !== 'all') onchange({ unit: 'year', anchor: `${value}-01-01` });
			}}
		/>
	{:else}
		<label class="sr-only" for={`${id}-anchor`}>{m['stats.recent.period.select']()}</label>
		<select
			id={`${id}-anchor`}
			class="{filterControlClass} {anchorWidth} {focusRing}"
			value={anchor}
			onchange={(event) => onchange({ unit, anchor: event.currentTarget.value })}
		>
			{#each options as option (option.anchor)}<option value={option.anchor}>{option.label}</option>{/each}
		</select>
	{/if}
</div>
