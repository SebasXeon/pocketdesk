<script lang="ts">
	import { toast } from 'svelte-sonner';
	import Search from '@lucide/svelte/icons/search';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import type { AIAgent, KnowledgeSearch } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import KnowledgeTabs from '#lib/components/ai/KnowledgeTabs.svelte';

	let query = $state('');
	let agent = $state('');
	let agents = $state<AIAgent[]>([]);
	let result = $state<KnowledgeSearch | null>(null);
	let busy = $state(false);
	let ms = $state(0);

	$effect(() => {
		pb.collection('ai_agents')
			.getFullList<AIAgent>({ sort: 'name', fields: 'id,name' })
			.then((a) => (agents = a))
			.catch(() => {});
	});

	async function search(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		const t = performance.now();
		try {
			result = await pd<KnowledgeSearch>('/knowledge/search', { body: { query, agent, limit: 8 } });
			ms = Math.round(performance.now() - t);
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Search preview · Knowledge · PocketDesk</title></svelte:head>

<div class="max-w-4xl p-6">
	<div class="mb-2">
		<h1 class="text-xl font-semibold">Knowledge</h1>
		<p class="text-muted-foreground text-sm">Ask what a customer would ask and see the excerpts an agent would get.</p>
	</div>
	<KnowledgeTabs />

	<form class="mb-4 flex flex-wrap gap-2" onsubmit={search}>
		<Input class="min-w-64 flex-1" placeholder="Do you ship to Spain?" bind:value={query} required />
		<select class="border-input bg-background h-8 rounded-lg border px-2 text-sm" bind:value={agent} title="Search as this agent sees the knowledge base">
			<option value="">All knowledge</option>
			{#each agents as a (a.id)}<option value={a.id}>As {a.name}</option>{/each}
		</select>
		<Button type="submit" size="sm" disabled={busy}><Search /> Search</Button>
	</form>

	{#if result}
		<p class="text-muted-foreground mb-3 text-xs">
			{result.hits.length} results in {ms} ms · {result.semantic ? 'by meaning and keywords' : 'by keywords only'}
		</p>
		{#if result.warning}<p class="mb-3 text-sm text-amber-600 dark:text-amber-400">{result.warning}</p>{/if}
		<ol class="grid gap-3">
			{#each result.hits as h, i (h.chunk_id)}
				<li class="rounded-md border p-3">
					<div class="mb-1 flex flex-wrap items-center gap-2 text-sm">
						<span class="text-muted-foreground">#{i + 1}</span>
						<a class="font-medium hover:underline" href="/ai/knowledge/{h.item}">{h.title}</a>
						{#if h.heading}<span class="text-muted-foreground">› {h.heading}</span>{/if}
						<span class="ml-auto flex gap-1">
							{#if h.semantic}<Badge variant="secondary" title="Cosine similarity to the question">{(h.similarity * 100).toFixed(0)}% similar</Badge>{/if}
							{#if h.keyword}<Badge variant="outline">keyword match</Badge>{/if}
						</span>
					</div>
					<p class="line-clamp-6 text-sm whitespace-pre-wrap">{h.text}</p>
				</li>
			{:else}
				<li class="text-muted-foreground text-sm">Nothing matched. An agent would hand off or say it will check.</li>
			{/each}
		</ol>
	{/if}
</div>
