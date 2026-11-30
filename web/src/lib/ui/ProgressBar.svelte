<script lang="ts">
	interface Props {
		value: number;
		max?: number;
		label: string;
		height?: string;
		track?: string;
		fill?: string;
		class?: string;
	}

	let {
		value,
		max = 100,
		label,
		height = '0.25rem',
		track = 'var(--color-slate-200)',
		fill = 'var(--color-emerald-600)',
		class: className = ''
	}: Props = $props();

	const current = $derived(Math.max(0, Math.min(max, Number.isFinite(value) ? value : 0)));
</script>

<progress
	class={`native-progress ${className}`.trim()}
	value={current}
	{max}
	aria-label={label}
	style={`--progress-height: ${height}; --progress-track: ${track}; --progress-fill: ${fill};`}
></progress>

<style>
	.native-progress {
		appearance: none;
		-webkit-appearance: none;
		display: block;
		inline-size: 100%;
		block-size: var(--progress-height);
		min-inline-size: 0;
		border: 0 solid;
		border-radius: 9999px;
		overflow: clip;
		background: var(--progress-track);
	}

	.native-progress::-webkit-progress-bar {
		background: transparent;
	}

	.native-progress::-webkit-progress-value {
		border-radius: 9999px;
		background: var(--progress-fill);
		transition: inline-size 200ms ease;
	}

	.native-progress::-moz-progress-bar {
		border-radius: 9999px;
		background: var(--progress-fill);
		transition: inline-size 200ms ease;
	}

	@media (prefers-reduced-motion: reduce) {
		.native-progress::-webkit-progress-value,
		.native-progress::-moz-progress-bar {
			transition: none;
		}
	}
</style>
