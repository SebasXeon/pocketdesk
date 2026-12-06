<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import type { AITool } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Card from '#lib/components/ui/card/index.js';

	const id = $derived(page.params.id ?? '');
	let form = $state<AITool | null>(null);
	let schema = $state('');
	let headers = $state('');
	let headersSet = $state(false);

	$effect(() => {
		const tid = id;
		(async () => {
			try {
				const t = await pb.collection('ai_tools').getOne<AITool>(tid);
				form = t;
				schema = JSON.stringify(t.params_schema ?? { type: 'object', properties: {} }, null, 2);
				headersSet = (await pd<Record<string, boolean>>(`/secrets/ai_tools/${tid}`)).headers;
			} catch (err) {
				toast.error(errorMessage(err));
			}
		})();
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!form) return;
		let parsed: unknown;
		try {
			parsed = JSON.parse(schema);
		} catch {
			toast.error('The parameters schema is not valid JSON.');
			return;
		}
		if (headers.trim()) {
			try {
				const h = JSON.parse(headers);
				if (typeof h !== 'object' || Array.isArray(h) || Object.values(h).some((v) => typeof v !== 'string')) throw new Error();
			} catch {
				toast.error('Headers must be a JSON object of strings, like {"Authorization": "Bearer …"}.');
				return;
			}
		}
		const f = $state.snapshot(form);
		try {
			await pb.collection('ai_tools').update(id, {
				name: f.name, description: f.description, method: f.method, url: f.url, params_schema: parsed,
				requires_approval: f.requires_approval, timeout_ms: f.timeout_ms, enabled: f.enabled
			});
			if (headers.trim()) {
				headersSet = (await pd<Record<string, boolean>>(`/secrets/ai_tools/${id}`, { method: 'PUT', body: { headers } })).headers;
				headers = '';
			}
			toast.success('Tool saved');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function clearHeaders() {
		try {
			headersSet = (await pd<Record<string, boolean>>(`/secrets/ai_tools/${id}`, { method: 'PUT', body: { headers: '' } })).headers;
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function remove() {
		if (!confirm('Delete this tool?')) return;
		try {
			await pb.collection('ai_tools').delete(id);
			goto('/ai/tools');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>{form?.name ?? 'Tool'} · PocketDesk</title></svelte:head>

{#if form}
	<form class="grid max-w-3xl gap-4 p-6" onsubmit={save}>
		<div class="flex items-center gap-3">
			<h1 class="font-mono text-xl font-semibold">{form.name}</h1>
			<div class="ml-auto flex items-center gap-2"><Switch id="en" bind:checked={form.enabled} /><Label for="en">Enabled</Label></div>
		</div>
		<Card.Root>
			<Card.Content class="grid gap-3 pt-6">
				<div class="grid gap-1">
					<Label for="name">Name</Label>
					<Input id="name" required pattern={'[a-z][a-z0-9_]{0,63}'} bind:value={form.name} />
					<p class="text-muted-foreground text-xs">Lowercase letters, digits and underscores, such as lookup_order.</p>
				</div>
				<div class="grid gap-1">
					<Label for="desc">Description for the model</Label>
					<Textarea id="desc" rows={3} required bind:value={form.description} />
					<p class="text-muted-foreground text-xs">Say what it returns and when to use it. The model decides from this alone.</p>
				</div>
				<div class="grid gap-3 sm:grid-cols-[8rem_1fr]">
					<div class="grid gap-1">
						<Label for="m">Method</Label>
						<select id="m" class="border-input bg-background h-8 rounded-lg border px-2 text-sm" bind:value={form.method}>
							{#each ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'] as m (m)}<option>{m}</option>{/each}
						</select>
					</div>
					<div class="grid gap-1"><Label for="url">URL</Label><Input id="url" type="url" required bind:value={form.url} /></div>
				</div>
				<p class="text-muted-foreground text-xs">GET and DELETE send the arguments as query parameters; other methods as a JSON body.</p>
				<div class="grid gap-1">
					<Label for="schema">Parameters (JSON Schema)</Label>
					<Textarea id="schema" rows={8} class="font-mono text-xs" bind:value={schema} />
				</div>
				<div class="grid gap-1">
					<Label for="h">Headers {#if headersSet}<Badge variant="secondary" class="ml-1">set</Badge>{/if}</Label>
					<Textarea id="h" rows={2} class="font-mono text-xs" bind:value={headers} placeholder={headersSet ? 'Leave empty to keep the current headers' : '{"Authorization": "Bearer …"}'} />
					<p class="text-muted-foreground text-xs">
						Stored encrypted, never shown again.
						{#if headersSet}<button type="button" class="underline" onclick={clearHeaders}>Remove headers</button>{/if}
					</p>
				</div>
				<div class="grid gap-3 sm:grid-cols-2">
					<div class="grid gap-1"><Label for="t">Timeout (ms)</Label><Input id="t" type="number" min="0" max="60000" bind:value={form.timeout_ms} /></div>
					<div class="flex items-center gap-2 pt-5">
						<Switch id="ap" bind:checked={form.requires_approval} />
						<Label for="ap">A human approves each call</Label>
					</div>
				</div>
			</Card.Content>
		</Card.Root>
		<div class="flex gap-2">
			<Button type="submit">Save</Button>
			<Button type="button" variant="destructive" class="ml-auto" onclick={remove}>Delete tool</Button>
		</div>
	</form>
{:else}
	<p class="text-muted-foreground p-6 text-sm">Loading…</p>
{/if}
