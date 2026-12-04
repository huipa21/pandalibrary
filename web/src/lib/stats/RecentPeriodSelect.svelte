<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { displayPreferences } from '#lib/display/preferences.svelte.js';
	import { filterControlClass } from '#lib/catalog/filter-styles.js';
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
</script>

<div class="flex flex-wrap items-end gap-2">
	<label class="grid gap-1 text-xs font-medium text-slate-600" for={`${id}-unit`}>
		<span>{m['stats.recent.unit']()}</span>
		<select
			id={`${id}-unit`}
			class="{filterControlClass} {focusRing}"
			value={unit}
			onchange={(event) => onchange(currentPeriod(event.currentTarget.value as PeriodUnit, new Date(), timeZone))}
		>
			{#each PERIOD_UNITS as option (option)}<option value={option}>{unitLabel(option)}</option>{/each}
		</select>
	</label>

	{#if unit === 'year'}
		<YearSelect
			{year}
			label={m['stats.recent.period.select']()}
			class={focusRing}
			onchange={(value) => {
				if (value !== 'all') onchange({ unit: 'year', anchor: `${value}-01-01` });
			}}
		/>
	{:else}
		<label class="sr-only" for={`${id}-anchor`}>{m['stats.recent.period.select']()}</label>
		<select
			id={`${id}-anchor`}
			class="{filterControlClass} {focusRing}"
			value={anchor}
			onchange={(event) => onchange({ unit, anchor: event.currentTarget.value })}
		>
			{#each options as option (option.anchor)}<option value={option.anchor}>{option.label}</option>{/each}
		</select>
	{/if}
</div>
