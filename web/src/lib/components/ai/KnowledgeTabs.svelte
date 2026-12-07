<script lang="ts">
	import { page } from '$app/state';
	import { cn } from '#lib/utils.js';

	const tabs = [
		{ href: '/ai/knowledge', label: 'Items' },
		{ href: '/ai/knowledge/search', label: 'Search preview' },
		{ href: '/ai/knowledge/settings', label: 'Embeddings' }
	];
	const active = (href: string) =>
		href === '/ai/knowledge'
			? page.url.pathname === href || !/^\/ai\/knowledge\/(search|settings)/.test(page.url.pathname)
			: page.url.pathname.startsWith(href);
</script>

<div class="mb-4 flex gap-1 border-b">
	{#each tabs as t (t.href)}
		<a
			href={t.href}
			class={cn('-mb-px border-b-2 px-3 py-1.5 text-sm', active(t.href) ? 'border-primary font-medium' : 'text-muted-foreground hover:text-foreground border-transparent')}
			>{t.label}</a
		>
	{/each}
</div>
