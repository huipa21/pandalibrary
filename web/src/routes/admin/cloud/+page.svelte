<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { formatBytes } from '#lib/upload/queue.svelte.js';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { panelClass, primaryButton, secondaryButton } from '#lib/admin/ui.js';
	import { fetchCloudStatus, retryCloudFailures, runMaintenanceJob, saveCloudTargets } from '#lib/admin/api.js';
	import type { CloudStatus, CloudTargetStatus } from '#lib/admin/cloud.js';

	type Status = 'loading' | 'ready' | 'error';

	let status = $state<Status>('loading');
	let data = $state<CloudStatus | null>(null);
	let loadError = $state('');
	let actionError = $state('');
	let busy = $state(false);
	let controller: AbortController | null = null;

	onMount(() => {
		void load();
		return () => controller?.abort();
	});

	function targetLabel(target: string): string {
		if (target === 'onedrive') return 'OneDrive';
		if (target === 'baidu') return 'Baidu Netdisk';
		return target;
	}

	async function load() {
		controller?.abort();
		controller = new AbortController();
		const signal = controller.signal;
		status = 'loading';
		loadError = '';
		actionError = '';
		try {
			const fresh = await fetchCloudStatus(signal);
			if (signal.aborted) return;
			data = fresh;
			status = 'ready';
		} catch (cause) {
			if (signal.aborted) return;
			console.error('Could not load cloud backup status', cause);
			loadError = m['admin.cloud.load_error']();
			status = 'error';
		}
	}

	async function toggle(target: CloudTargetStatus) {
		if (!data?.targets) return;
		const next: Record<string, boolean> = {};
		for (const entry of data.targets) {
			next[entry.target] = entry.target === target.target ? !target.enabled : entry.enabled;
		}
		busy = true;
		actionError = '';
		try {
			const targets = await saveCloudTargets(next);
			data = { ...data, targets };
			pushToast({ kind: 'success', message: m['admin.cloud.saved']() });
		} catch (cause) {
			console.error('Could not save cloud backup targets', cause);
			actionError = m['admin.cloud.action_error']();
		} finally {
			busy = false;
		}
	}

	async function syncNow() {
		busy = true;
		actionError = '';
		try {
			await runMaintenanceJob('cloud-sync');
			pushToast({ kind: 'success', message: m['admin.cloud.sync_started']() });
		} catch (cause) {
			console.error('Could not start cloud sync', cause);
			actionError = m['admin.cloud.action_error']();
		} finally {
			busy = false;
		}
	}

	async function retry(target: CloudTargetStatus) {
		busy = true;
		actionError = '';
		try {
			const targets = await retryCloudFailures(target.target);
			data = data ? { ...data, targets } : data;
		} catch (cause) {
			console.error('Could not retry cloud uploads', cause);
			actionError = m['admin.cloud.action_error']();
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head>
	<title>{m['admin.tabs.cloud']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-6" aria-labelledby="cloud-heading">
	<h1 id="cloud-heading" class="sr-only">{m['admin.tabs.cloud']()}</h1>

	{#if status === 'loading'}
		<section class={panelClass} aria-busy="true">
			<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.loading']()}</p>
		</section>
	{:else if status === 'error'}
		<section class={panelClass}>
			<AppMessage kind="error" inline message={loadError} action={{ label: m['admin.retry'](), onclick: load }} />
		</section>
	{:else if data && !data.enabled}
		<section class={panelClass}>
			<p class="text-sm text-slate-600">{m['admin.cloud.disabled']()}</p>
		</section>
	{:else if data}
		<section class={panelClass} aria-labelledby="cloud-overview-heading">
			<div class="flex flex-wrap items-start justify-between gap-3 border-b border-slate-200 pb-4">
				<div class="space-y-1">
					<h2 id="cloud-overview-heading" class="text-xl font-semibold">{m['admin.tabs.cloud']()}</h2>
					<p class="max-w-3xl text-sm text-slate-600">{m['admin.cloud.lead']()}</p>
				</div>
				<div class="flex flex-wrap gap-2">
					<button type="button" class={secondaryButton} disabled={busy} onclick={load}>
						{m['admin.storage.refresh']()}
					</button>
					<button type="button" class={primaryButton} disabled={busy} onclick={syncNow}>
						{m['admin.cloud.sync_now']()}
					</button>
				</div>
			</div>

			{#if data.policy}
				{#if data.policy.tier_enabled}
					<p class="text-sm text-slate-600">
						{m['admin.cloud.policy']({
							hot: data.policy.hot_days,
							evict: data.policy.evict_days,
							cache: formatBytes(data.policy.cache_bytes)
						})}
					</p>
				{:else}
					<p class="text-sm text-slate-600">{m['admin.cloud.tier_off']()}</p>
				{/if}
			{/if}
			{#if data.retain}
				<p class="text-xs text-slate-500">{m['admin.cloud.snapshot_retention']({ count: data.retain })}</p>
			{/if}
			{#if actionError}
				<AppMessage kind="error" inline message={actionError} />
			{/if}

			{#if (data.targets ?? []).length === 0}
				<p class="text-sm text-slate-600">{m['admin.cloud.empty']()}</p>
			{:else}
				<div class="grid gap-4 lg:grid-cols-2">
					{#each data.targets ?? [] as target (target.target)}
						<article class="space-y-3 rounded-lg border border-slate-200 p-4">
							<header class="flex items-center justify-between gap-3">
								<h3 class="text-base font-semibold">{targetLabel(target.target)}</h3>
								<label class="flex items-center gap-2 text-sm font-medium">
									<input
										type="checkbox"
										checked={target.enabled}
										disabled={busy}
										onchange={() => toggle(target)}
									/>
									<span>{m['admin.cloud.enabled']()}</span>
								</label>
							</header>

							<dl class="grid grid-cols-2 gap-2 text-sm sm:grid-cols-4">
								<div>
									<dt class="text-xs text-slate-500">{m['admin.cloud.done']()}</dt>
									<dd class="font-semibold tabular-nums">{target.done}</dd>
								</div>
								<div>
									<dt class="text-xs text-slate-500">{m['admin.cloud.pending']()}</dt>
									<dd class="font-semibold tabular-nums">{target.pending + target.uploading}</dd>
								</div>
								<div>
									<dt class="text-xs text-slate-500">{m['admin.cloud.failed']()}</dt>
									<dd class="font-semibold tabular-nums">{target.failed}</dd>
								</div>
								<div>
									<dt class="text-xs text-slate-500">{m['admin.cloud.unsupported']()}</dt>
									<dd class="font-semibold tabular-nums">{target.unsupported}</dd>
								</div>
							</dl>

							<div class="flex flex-wrap items-center justify-between gap-3">
								<span class="text-xs text-slate-500 tabular-nums">{formatBytes(target.bytes)}</span>
								<button
									type="button"
									class={secondaryButton}
									disabled={busy || target.failed === 0}
									onclick={() => retry(target)}
								>
									{m['admin.cloud.retry_failed']()}
								</button>
							</div>
						</article>
					{/each}
				</div>
			{/if}
		</section>
	{/if}
</section>
