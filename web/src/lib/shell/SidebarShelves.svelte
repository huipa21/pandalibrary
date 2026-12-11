<script lang="ts">
	import ShelfNavigation from '#lib/shelves/ShelfNavigation.svelte';

	let { pathname }: { pathname: string } = $props();
</script>

<ShelfNavigation {pathname} />
