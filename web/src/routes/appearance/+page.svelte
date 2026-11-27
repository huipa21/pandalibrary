<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { settingsPath } from '#lib/settings/tabs.js';

	onMount(() => {
		void goto(settingsPath('appearance'), { replaceState: true });
	});
</script>
