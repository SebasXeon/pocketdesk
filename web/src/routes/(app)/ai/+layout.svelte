<script lang="ts">
	import { page } from '$app/state';
	import { auth } from '#lib/auth.svelte.js';
	import { cn } from '#lib/utils.js';

	let { children } = $props();
	const links = [
		{ href: '/ai/agents', label: 'Agents' },
		{ href: '/ai/knowledge', label: 'Knowledge' },
		{ href: '/ai/providers', label: 'Model providers' },
		{ href: '/ai/tools', label: 'HTTP tools' },
		{ href: '/ai/runs', label: 'Run log' }
	];
</script>

<div class="flex h-full">
	<nav class={cn('w-52 shrink-0 border-r p-3', !auth.isAdmin && 'hidden')}>
		<h2 class="mb-2 px-2 font-semibold">AI</h2>
		{#each links as l (l.href)}
			<a
				href={l.href}
				class={cn('hover:bg-accent block rounded px-2 py-1 text-sm', page.url.pathname.startsWith(l.href) && 'bg-accent font-medium')}
				>{l.label}</a
			>
		{/each}
	</nav>
	<div class="min-w-0 flex-1 overflow-y-auto">
		{#if auth.isAdmin || page.url.pathname.startsWith('/ai/runs')}
			{@render children()}
		{:else}
			<p class="text-muted-foreground p-6 text-sm">Only admins can manage AI.</p>
		{/if}
	</div>
</div>
