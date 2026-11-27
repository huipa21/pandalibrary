<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { settingsTabFromPath } from '#lib/settings/tabs.js';

	const valid = $derived(settingsTabFromPath(page.url.pathname) !== null);
</script>

<svelte:head>
	<title>{m['settings.dialog.title']()} · {m['common.app_name']()}</title>
</svelte:head>

<p class="sr-only">{valid ? m['settings.dialog.title']() : ''}</p>
