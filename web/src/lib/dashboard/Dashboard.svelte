<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import DashboardRow from './DashboardRow.svelte';
	import { DASHBOARD_SECTIONS } from './layout.js';
</script>

<svelte:head>
	<title>{m['stats.dashboard.overview']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-3" aria-labelledby="dashboard-heading">
	<h1 id="dashboard-heading" class="sr-only">{m['stats.dashboard.overview']()}</h1>

	<div class="space-y-3">
		{#each DASHBOARD_SECTIONS as id (id)}
			<DashboardRow {id} />
		{/each}
	</div>
</section>
