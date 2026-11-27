<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
</script>

<svelte:head>
	<title>{m['settings.dialog.title']()} · {m['common.app_name']()}</title>
</svelte:head>

<p class="sr-only">{m['settings.dialog.title']()}</p>
