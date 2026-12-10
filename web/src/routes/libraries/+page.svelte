<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import * as m from '#lib/paraglide/messages.js';
	import { listAllLibraries } from '#lib/catalog/api.js';

	// The library list is no longer a destination: PandaLibrary has one public
	// library, and the sidebar links every library directly.
	onMount(() => {
		let cancelled = false;
		void listAllLibraries()
			.then((libraries) => {
				if (cancelled) return;
				const target = libraries.find((library) => !library.personal) ?? libraries[0];
				return goto(target ? `/library/${target.id}` : '/', { replaceState: true });
			})
			.catch(() => {
				if (!cancelled) void goto('/', { replaceState: true });
			});
		return () => {
			cancelled = true;
		};
	});
</script>

<svelte:head>
	<title>{m['organize.libraries']()} · {m['common.app_name']()}</title>
</svelte:head>

<p use:showLoadingAfterDelay class="p-4 text-slate-600" role="status">{m['catalog.loading']()}</p>
