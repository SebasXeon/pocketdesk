<script lang="ts">
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import Plus from '@lucide/svelte/icons/plus';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import type { AIAgent, KnowledgeItem, KnowledgeStatus } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import KnowledgeTabs from '#lib/components/ai/KnowledgeTabs.svelte';
	import IndexStatusBadge from '#lib/components/ai/IndexStatusBadge.svelte';

	let items = $state<KnowledgeItem[]>([]);
	let agents = $state<Record<string, string>>({});
	let status = $state<KnowledgeStatus | null>(null);
	let filter = $state('');

	const shown = $derived(
		items.filter((i) => !filter.trim() || (i.title + ' ' + i.content).toLowerCase().includes(filter.trim().toLowerCase()))
	);

	async function load() {
		try {
			items = await pb.collection('knowledge_items').getFullList<KnowledgeItem>({ sort: 'title', fields: 'id,title,enabled,agents,index_status,index_error,chunk_count,updated,content' });
			status = await pd<KnowledgeStatus>('/knowledge/status');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	$effect(() => {
		load();
		pb.collection('ai_agents')
			.getFullList<AIAgent>({ fields: 'id,name' })
			.then((a) => (agents = Object.fromEntries(a.map((x) => [x.id, x.name]))))
			.catch(() => {});
		// Indexing status changes on the server.
		pb.collection('knowledge_items').subscribe('*', (e) => {
			const i = items.findIndex((x) => x.id === e.record.id);
			if (e.action === 'delete') items = items.filter((x) => x.id !== e.record.id);
			else if (i >= 0) items[i] = e.record as unknown as KnowledgeItem;
			else items = [...items, e.record as unknown as KnowledgeItem];
		}).catch(() => {});
	});
	onDestroy(() => pb.collection('knowledge_items').unsubscribe('*').catch(() => {}));

	async function create() {
		try {
			const it = await pb.collection('knowledge_items').create<KnowledgeItem>({ kind: 'snippet', title: 'New snippet', content: '', enabled: false });
			goto(`/ai/knowledge/${it.id}`);
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function setEnabled(it: KnowledgeItem, v: boolean) {
		try {
			await pb.collection('knowledge_items').update(it.id, { enabled: v });
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>Knowledge · PocketDesk</title></svelte:head>

<div class="max-w-5xl p-6">
	<div class="mb-2 flex items-center">
		<div>
			<h1 class="text-xl font-semibold">Knowledge</h1>
			<p class="text-muted-foreground text-sm">What your AI agents know: policies, prices, product details, how-tos. Agents search it before answering.</p>
		</div>
		<Button class="ml-auto" size="sm" onclick={create}><Plus /> New snippet</Button>
	</div>
	<KnowledgeTabs />

	{#if status && !status.configured}
		<div class="mb-4 rounded-md border p-3 text-sm {status.error ? 'border-destructive/40' : ''}">
			{#if status.error}
				<p class="text-destructive font-medium">Embeddings are not working: {status.error}</p>
			{:else}
				<p class="font-medium">Searching by keywords only.</p>
			{/if}
			<p class="text-muted-foreground">Set up an embedding model under <a class="underline" href="/ai/knowledge/settings">Embeddings</a> so agents find answers by meaning, not just matching words.</p>
		</div>
	{/if}

	<div class="mb-3 flex items-center gap-3">
		<Input class="max-w-xs" placeholder="Filter…" bind:value={filter} />
		{#if status}
			<p class="text-muted-foreground ml-auto text-xs">
				{items.length} items · {status.chunks} chunks{status.configured ? ` · ${status.vectors} vectors (${status.model}, ${status.dimensions} dims)` : ''}
			</p>
		{/if}
	</div>

	<Table.Root>
		<Table.Header>
			<Table.Row><Table.Head>Title</Table.Head><Table.Head>Agents</Table.Head><Table.Head>Chunks</Table.Head><Table.Head>Index</Table.Head><Table.Head>Enabled</Table.Head></Table.Row>
		</Table.Header>
		<Table.Body>
			{#each shown as it (it.id)}
				<Table.Row>
					<Table.Cell class="max-w-80"><a class="block truncate hover:underline" href="/ai/knowledge/{it.id}">{it.title}</a></Table.Cell>
					<Table.Cell class="text-muted-foreground max-w-48 truncate text-sm">{it.agents?.length ? it.agents.map((a) => agents[a] ?? '?').join(', ') : 'All'}</Table.Cell>
					<Table.Cell>{it.chunk_count || '—'}</Table.Cell>
					<Table.Cell><IndexStatusBadge status={it.index_status} error={it.index_error} /></Table.Cell>
					<Table.Cell><Switch checked={it.enabled} onCheckedChange={(v) => setEnabled(it, v)} /></Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row><Table.Cell colspan={5} class="text-muted-foreground">{items.length ? 'Nothing matches the filter.' : 'No knowledge yet. Add a snippet with your shipping policy, opening hours or FAQs.'}</Table.Cell></Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>
