<script lang="ts">
	import { toast } from 'svelte-sonner';
	import Plus from '@lucide/svelte/icons/plus';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import type { AIProvider } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';

	let providers = $state<AIProvider[]>([]);
	let keySet = $state<Record<string, boolean>>({});
	let open = $state(false);
	let editing = $state<AIProvider | null>(null);
	let form = $state({ name: '', kind: 'anthropic' as AIProvider['kind'], base_url: '', refusal_fallbacks: true, api_key: '' });

	async function load() {
		try {
			providers = await pb.collection('ai_providers').getFullList<AIProvider>({ sort: 'name' });
			const st = await Promise.all(providers.map((p) => pd<Record<string, boolean>>(`/secrets/ai_providers/${p.id}`)));
			keySet = Object.fromEntries(providers.map((p, i) => [p.id, st[i].api_key]));
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
	$effect(() => {
		load();
	});

	function edit(p: AIProvider | null) {
		editing = p;
		form = p
			? { name: p.name, kind: p.kind, base_url: p.base_url, refusal_fallbacks: p.refusal_fallbacks, api_key: '' }
			: { name: '', kind: 'anthropic', base_url: '', refusal_fallbacks: true, api_key: '' };
		open = true;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		const { api_key, ...fields } = $state.snapshot(form);
		try {
			const rec = editing
				? await pb.collection('ai_providers').update<AIProvider>(editing.id, fields)
				: await pb.collection('ai_providers').create<AIProvider>(fields);
			if (api_key.trim()) await pd(`/secrets/ai_providers/${rec.id}`, { method: 'PUT', body: { api_key } });
			open = false;
			load();
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function remove(p: AIProvider) {
		if (!confirm(`Delete ${p.name}? Agents using it stop working.`)) return;
		try {
			await pb.collection('ai_providers').delete(p.id);
			load();
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>Model providers · PocketDesk</title></svelte:head>

<div class="max-w-4xl p-6">
	<div class="mb-4 flex items-center">
		<div>
			<h1 class="text-xl font-semibold">Model providers</h1>
			<p class="text-muted-foreground text-sm">The Claude API, or any OpenAI-compatible endpoint (OpenAI, OpenRouter, Ollama, vLLM).</p>
		</div>
		<Button class="ml-auto" size="sm" onclick={() => edit(null)}><Plus /> New provider</Button>
	</div>
	<Table.Root>
		<Table.Header>
			<Table.Row><Table.Head>Name</Table.Head><Table.Head>Kind</Table.Head><Table.Head>API key</Table.Head><Table.Head></Table.Head></Table.Row>
		</Table.Header>
		<Table.Body>
			{#each providers as p (p.id)}
				<Table.Row>
					<Table.Cell class="font-medium">{p.name}</Table.Cell>
					<Table.Cell>{p.kind === 'anthropic' ? 'Claude API' : 'OpenAI-compatible'}{p.base_url ? ` · ${p.base_url}` : ''}</Table.Cell>
					<Table.Cell>{#if keySet[p.id]}<Badge variant="secondary">set</Badge>{:else}<Badge variant="outline">not set</Badge>{/if}</Table.Cell>
					<Table.Cell class="text-right">
						<Button size="sm" variant="ghost" onclick={() => edit(p)}>Edit</Button>
						<Button size="sm" variant="ghost" class="text-destructive" onclick={() => remove(p)}>Delete</Button>
					</Table.Cell>
				</Table.Row>
			{:else}
				<Table.Row><Table.Cell colspan={4} class="text-muted-foreground">No providers yet.</Table.Cell></Table.Row>
			{/each}
		</Table.Body>
	</Table.Root>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header><Dialog.Title>{editing ? 'Edit provider' : 'New provider'}</Dialog.Title></Dialog.Header>
		<form class="grid gap-3" onsubmit={save}>
			<div class="grid gap-1"><Label for="n">Name</Label><Input id="n" required bind:value={form.name} placeholder="Claude" /></div>
			<div class="grid gap-1">
				<Label for="k">Kind</Label>
				<select id="k" class="border-input bg-background h-8 rounded-lg border px-2 text-sm" bind:value={form.kind}>
					<option value="anthropic">Claude API (Anthropic)</option>
					<option value="openai_compat">OpenAI-compatible</option>
				</select>
			</div>
			<div class="grid gap-1">
				<Label for="u">Base URL</Label>
				<Input id="u" type="url" bind:value={form.base_url} placeholder={form.kind === 'anthropic' ? 'https://api.anthropic.com (default)' : 'https://api.openai.com/v1'} />
			</div>
			<div class="grid gap-1">
				<Label for="key">API key {#if editing && keySet[editing.id]}<Badge variant="secondary" class="ml-1">set</Badge>{/if}</Label>
				<Input id="key" type="password" autocomplete="off" bind:value={form.api_key} placeholder={editing && keySet[editing.id] ? 'Leave empty to keep the current key' : ''} />
				<p class="text-muted-foreground text-xs">Stored encrypted; never shown again.</p>
			</div>
			{#if form.kind === 'anthropic'}
				<div class="flex items-start gap-2">
					<Switch id="fb" bind:checked={form.refusal_fallbacks} />
					<Label for="fb" class="leading-snug font-normal">Refusal fallbacks: when a model declines for policy reasons, the API retries on its default fallback model. Models without fallbacks ignore this.</Label>
				</div>
			{/if}
			<Dialog.Footer><Button type="submit">Save</Button></Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
