<script lang="ts">
	import { page } from '$app/state';
	import { auth } from '#lib/auth.svelte.js';
	import { cn } from '#lib/utils.js';

	let { children } = $props();
	const links = [
		{ href: '/automations', label: 'Rules', exact: true },
		{ href: '/automations/runs', label: 'Run log', exact: false }
	];
	const active = (l: (typeof links)[number]) =>
		l.exact ? page.url.pathname === l.href || (!page.url.pathname.startsWith('/automations/runs') && page.url.pathname.startsWith(l.href)) : page.url.pathname.startsWith(l.href);
</script>

<div class="flex h-full">
	<nav class="w-52 shrink-0 border-r p-3">
		<h2 class="mb-2 px-2 font-semibold">Automations</h2>
		{#each links as l (l.href)}
			<a href={l.href} class={cn('hover:bg-accent block rounded px-2 py-1 text-sm', active(l) && 'bg-accent font-medium')}>{l.label}</a>
		{/each}
	</nav>
	<div class="min-w-0 flex-1 overflow-y-auto">
		{#if auth.isAdmin}
			{@render children()}
		{:else}
			<p class="text-muted-foreground p-6 text-sm">Only admins can manage automations.</p>
		{/if}
	</div>
</div>
