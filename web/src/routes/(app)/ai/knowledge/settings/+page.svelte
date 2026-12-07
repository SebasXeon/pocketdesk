<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import { SETTINGS_ID, type AIProvider, type KnowledgeStatus, type Settings } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import KnowledgeTabs from '#lib/components/ai/KnowledgeTabs.svelte';

	const presets = [
		{ label: 'OpenAI', model: 'text-embedding-3-small', dims: 0, hint: 'Base URL empty (api.openai.com). Set dimensions to 512 to save memory.' },
		{ label: 'Voyage AI', model: 'voyage-3.5', dims: 0, hint: 'Base URL https://api.voyageai.com/v1. Leave dimensions at 0.' },
		{ label: 'Ollama', model: 'nomic-embed-text', dims: 0, hint: 'Base URL http://ollama:11434/v1 (your Ollama address). No API key needed.' },
		{ label: 'Gemini', model: 'gemini-embedding-001', dims: 0, hint: 'Base URL https://generativelanguage.googleapis.com/v1beta/openai.' }
	];

	let providers = $state<AIProvider[]>([]);
	let form = $state({ embedding_provider: '', embedding_model: '', embedding_dimensions: 0 });
	let saved = $state('');
	let status = $state<KnowledgeStatus | null>(null);
	let test = $state('');
	let busy = $state(false);
	let hint = $state('');

	async function loadStatus() {
		status = await pd<KnowledgeStatus>('/knowledge/status');
	}

	$effect(() => {
		(async () => {
			try {
				providers = await pb.collection('ai_providers').getFullList<AIProvider>({ sort: 'name' });
				const s = await pb.collection('pd_settings').getOne<Settings>(SETTINGS_ID);
				form = { embedding_provider: s.embedding_provider, embedding_model: s.embedding_model, embedding_dimensions: s.embedding_dimensions ?? 0 };
				saved = JSON.stringify(form);
				await loadStatus();
			} catch (err) {
				toast.error(errorMessage(err));
			}
		})();
	});

	const compatible = $derived(providers.filter((p) => p.kind === 'openai_compat'));
	const changed = $derived(JSON.stringify(form) !== saved);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (saved) {
			const before = JSON.parse(saved) as typeof form;
			const reembed = before.embedding_provider && (before.embedding_model !== form.embedding_model || before.embedding_dimensions !== form.embedding_dimensions || before.embedding_provider !== form.embedding_provider);
			if (reembed && !confirm('Changing the embedding model re-embeds every item. Continue?')) return;
		}
		busy = true;
		try {
			await pb.collection('pd_settings').update(SETTINGS_ID, { ...form, embedding_model: form.embedding_model.trim() });
			saved = JSON.stringify(form);
			toast.success('Saved. Items are re-indexed in the background.');
			await loadStatus();
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			busy = false;
		}
	}

	async function runTest() {
		test = 'Testing…';
		try {
			const r = await pd<{ model: string; dimensions: number; ms: number }>('/knowledge/test', { method: 'POST' });
			test = `Works: ${r.model} returned ${r.dimensions} dimensions in ${r.ms} ms.`;
		} catch (err) {
			test = errorMessage(err);
		}
	}

	async function reindex() {
		if (!confirm('Re-chunk and re-embed every item now?')) return;
		try {
			await pd('/knowledge/reindex', { method: 'POST' });
			toast.success('Re-indexing started');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	function usePreset(p: (typeof presets)[number]) {
		form.embedding_model = p.model;
		form.embedding_dimensions = p.dims;
		hint = p.hint;
	}
</script>

<svelte:head><title>Embeddings · Knowledge · PocketDesk</title></svelte:head>

<div class="max-w-3xl p-6">
	<div class="mb-2">
		<h1 class="text-xl font-semibold">Knowledge</h1>
		<p class="text-muted-foreground text-sm">Embeddings let agents find answers by meaning ("delivery time" finds "we ship in 2 days"). Without them, search matches words only.</p>
	</div>
	<KnowledgeTabs />

	<form class="grid gap-4" onsubmit={save}>
		<Card.Root>
			<Card.Header><Card.Title>Embedding model</Card.Title></Card.Header>
			<Card.Content class="grid gap-3">
				<div class="grid gap-1">
					<Label for="prov">Provider</Label>
					<select id="prov" class="border-input bg-background h-8 rounded-lg border px-2 text-sm" bind:value={form.embedding_provider}>
						<option value="">None (keywords only)</option>
						{#each compatible as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
					</select>
					<p class="text-muted-foreground text-xs">
						An OpenAI-compatible provider from <a class="underline" href="/ai/providers">Model providers</a>: OpenAI, Voyage AI, Ollama, Gemini or OpenRouter. Claude has no embeddings API, so add one of these even if your agents use Claude.
					</p>
				</div>
				<div class="flex flex-wrap gap-1">
					{#each presets as p (p.label)}<Button type="button" size="xs" variant="outline" onclick={() => usePreset(p)}>{p.label}</Button>{/each}
				</div>
				{#if hint}<p class="text-muted-foreground text-xs">{hint}</p>{/if}
				<div class="grid gap-3 sm:grid-cols-[1fr_10rem]">
					<div class="grid gap-1">
						<Label for="model">Model</Label>
						<Input id="model" bind:value={form.embedding_model} placeholder="text-embedding-3-small" />
					</div>
					<div class="grid gap-1">
						<Label for="dims">Dimensions</Label>
						<Input id="dims" type="number" min="0" max="8192" bind:value={form.embedding_dimensions} />
					</div>
				</div>
				<p class="text-muted-foreground text-xs">Dimensions 0 uses the model's default. Fewer dimensions use less memory; only some models accept it, such as OpenAI's text-embedding-3.</p>
				<div class="flex flex-wrap items-center gap-2">
					<Button type="submit" disabled={busy || !changed}>Save</Button>
					<Button type="button" variant="outline" onclick={runTest} disabled={changed || !form.embedding_provider}>Test</Button>
					{#if test}<span class="text-sm">{test}</span>{/if}
				</div>
			</Card.Content>
		</Card.Root>
	</form>

	{#if status}
		<Card.Root class="mt-4">
			<Card.Header><Card.Title>Index</Card.Title></Card.Header>
			<Card.Content class="grid gap-2 text-sm">
				{#if status.error}<p class="text-destructive">{status.error}</p>{/if}
				<p>
					{status.configured ? `Using ${status.model}.` : 'Keywords only.'}
					{status.chunks} chunks, {status.vectors} with vectors{status.dimensions ? ` of ${status.dimensions} dimensions` : ''}.
				</p>
				<p class="text-muted-foreground">
					{#each Object.entries(status.items) as [k, n] (k)}<span class="mr-3">{k || 'new'}: {n}</span>{/each}
				</p>
				<div><Button size="sm" variant="outline" onclick={reindex}>Re-index everything</Button></div>
			</Card.Content>
		</Card.Root>
	{/if}
</div>
