<script lang="ts">
	import { annotationAssetUrl, releaseAnnotationAssetUrl } from './assets/asset-cache.js';

	let { sha256, alt, class: className = 'max-w-full rounded border border-slate-200' }: {
		sha256: string;
		alt: string;
		class?: string;
	} = $props();

	let url = $state<string | null>(null);

	$effect(() => {
		const hash = sha256;
		let created: string | null = null;
		let cancelled = false;
		url = null;
		void annotationAssetUrl(hash).then((next) => {
			// A superseded hash or an unmounted image drops the URL it no longer renders.
			if (cancelled) {
				releaseAnnotationAssetUrl(next);
				return;
			}
			created = next;
			url = next;
		}).catch(() => {
			if (!cancelled) url = null;
		});
		return () => {
			cancelled = true;
			// `created` is local, so cleanup never depends on state the effect itself cleared.
			if (created) releaseAnnotationAssetUrl(created);
		};
	});
</script>

{#if url}
	<img src={url} {alt} loading="lazy" decoding="async" class={className} />
{:else}
	<span class="text-xs text-slate-500">{alt}</span>
{/if}
