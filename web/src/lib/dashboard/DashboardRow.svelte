<script lang="ts">
	import BookStrip from '#lib/catalog/BookStrip.svelte';
	import { listDashboardBooks } from './api.js';
	import { sectionLabel } from './labels.js';
	import type { DashboardSection } from './layout.js';

	let { id }: { id: DashboardSection } = $props();
	const label = $derived(sectionLabel(id));
</script>

<BookStrip
	{label}
	headingId={`dashboard-${id}`}
	testId={id}
	fetcher={(cursor, signal) => listDashboardBooks(id, { cursor, signal })}
	browseHref="/"
/>
