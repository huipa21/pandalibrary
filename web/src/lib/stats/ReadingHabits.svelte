<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { formatHours } from './api.js';

	interface Props {
		mode: 'weekdays' | 'hours';
		/** Active seconds per bucket: 7 weekdays (Monday first) or 24 hours. */
		values: number[];
	}

	let { mode, values }: Props = $props();
	const hoursValues = $derived(values.map((seconds) => seconds / 3600));
	const peak = $derived(Math.max(1 / 3600, ...hoursValues));
	const locale = $derived(getLocale());
	const dateLocale = $derived(getLocale());
	const weekdayNames = $derived(Array.from({ length: 7 }, (_, index) =>
		new Intl.DateTimeFormat(dateLocale, { weekday: 'long', timeZone: 'UTC' }).format(new Date(Date.UTC(2024, 0, 1 + index)))));
	const weekdayLabels = $derived(Array.from({ length: 7 }, (_, index) =>
		new Intl.DateTimeFormat(dateLocale, { weekday: 'short', timeZone: 'UTC' }).format(new Date(Date.UTC(2024, 0, 1 + index)))));
	const numberFormatter = $derived(new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 }));
	const empty = $derived(!hoursValues.some((hours) => hours > 0));

	function hoursLabel(hours: number): string {
		return formatHours(hours * 3600);
	}

	function hourLabel(hour: number): string {
		return String(hour === 0 ? 24 : hour);
	}

	function hourRange(hour: number): string {
		return m['stats.reading.hour_range']({
			from: `${hourLabel(hour)}:00`,
			to: `${hourLabel(hour + 1)}:00`
		});
	}

	function point(radius: number, angle: number): string {
		return `${160 + radius * Math.sin(angle)} ${160 - radius * Math.cos(angle)}`;
	}

	function radialBar(hour: number, radius: number): string {
		const start = (hour + 0.08) * Math.PI / 12;
		const end = (hour + 0.92) * Math.PI / 12;
		return `M ${point(16, start)} L ${point(radius, start)} A ${radius} ${radius} 0 0 1 ${point(radius, end)} L ${point(16, end)} A 16 16 0 0 0 ${point(16, start)} Z`;
	}
</script>

<div>
	<h3 class="mb-3 text-sm font-semibold text-slate-900">{mode === 'weekdays' ? m['stats.reading.weekdays']() : m['stats.reading.time_range']()}</h3>
	<div class="habits">
		{#if empty}
			<p class="empty" role="status">{m['stats.reading.habits_empty']()}</p>
		{:else}
			{#if mode === 'weekdays'}
				<figure>
					<svg class="weekday-chart" viewBox="0 0 350 350" role="img" aria-label={m['stats.reading.weekdays']()}>
						<line x1="0" y1="294" x2="350" y2="294" class="axis" />
						{#each hoursValues as hours, index}
							<g>
								<rect x={index * 50 + 9} y={294 - hours / peak * 240} width="32" height={hours / peak * 240} rx="3" class="bar">
									<title>{weekdayNames[index]}: {hoursLabel(hours)}</title>
								</rect>
								<text x={index * 50 + 25} y={284 - hours / peak * 240} class="value">{numberFormatter.format(hours)}</text>
								<text x={index * 50 + 25} y="318" class="weekday-label">{weekdayLabels[index]}</text>
							</g>
						{/each}
					</svg>
				</figure>
			{:else}
				<figure>
					<svg class="hour-chart" viewBox="0 0 320 320" role="img" aria-label={m['stats.reading.time_range']()}>
						{#each [16, 41, 66, 91, 116] as radius}
							<circle cx="160" cy="160" r={radius} class="hour-guide" aria-hidden="true" />
						{/each}
						{#each hoursValues as hours, hour}
							<g>
								{#if hours > 0}
									<path d={radialBar(hour, 16 + hours / peak * 100)} class="bar">
										<title>{hourRange(hour)}: {hoursLabel(hours)}</title>
									</path>
								{:else}
									<title>{hourRange(hour)}: {hoursLabel(hours)}</title>
								{/if}
								<text x={160 + 141 * Math.sin(hour * Math.PI / 12)} y={160 - 141 * Math.cos(hour * Math.PI / 12)} class="hour-label">{hourLabel(hour)}</text>
							</g>
						{/each}
					</svg>
				</figure>
			{/if}
		{/if}
	</div>
</div>

<style>
	.habits { display: grid; gap: 1rem; min-width: 0; }
	figure { margin: 0; min-width: 0; }
	svg { display: block; width: 100%; max-width: 22rem; margin: 0 auto; }
	.axis { stroke: var(--shell-border); }
	.bar { fill: var(--chart-accent); }
	.hour-guide { fill: none; stroke: var(--shell-border); stroke-width: 1; }
	text { text-anchor: middle; fill: var(--shell-muted); font-family: inherit; }
	.weekday-label { font-size: 11px; }
	.value { font-size: 11px; fill: var(--shell-text); }
	.hour-label { font-size: 10px; dominant-baseline: middle; font-variant-numeric: tabular-nums; }
	.empty { margin: 0; border: 1px dashed var(--shell-border); border-radius: 6px; padding: 1.5rem; color: var(--shell-muted); text-align: center; }
</style>
