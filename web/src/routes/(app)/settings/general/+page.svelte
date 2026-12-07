<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { pb, errorMessage } from '#lib/pb.js';
	import { SETTINGS_ID, type AIAgent, type AIProvider, type Settings } from '#lib/types.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import * as Card from '#lib/components/ui/card/index.js';

	let form = $state({
		ai_enabled: false,
		default_ai_agent: '',
		workspace_instructions: '',
		copilot_provider: '',
		copilot_model: '',
		transcription_provider: '',
		transcription_model: ''
	});
	let providers = $state<AIProvider[]>([]);
	const compatible = $derived(providers.filter((p) => p.kind === 'openai_compat'));
	let agents = $state<AIAgent[]>([]);
	let loaded = $state(false);

	$effect(() => {
		(async () => {
			try {
				const s = await pb.collection('pd_settings').getOne<Settings>(SETTINGS_ID);
				form = {
					ai_enabled: s.ai_enabled,
					default_ai_agent: s.default_ai_agent,
					workspace_instructions: s.workspace_instructions,
					copilot_provider: s.copilot_provider ?? '',
					copilot_model: s.copilot_model ?? '',
					transcription_provider: s.transcription_provider ?? '',
					transcription_model: s.transcription_model ?? ''
				};
				agents = await pb.collection('ai_agents').getFullList<AIAgent>({ sort: 'name' });
				providers = await pb.collection('ai_providers').getFullList<AIProvider>({ sort: 'name' });
				loaded = true;
			} catch (err) {
				toast.error(errorMessage(err));
			}
		})();
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		try {
			await pb.collection('pd_settings').update(SETTINGS_ID, $state.snapshot(form));
			toast.success('Settings saved');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>General · PocketDesk</title></svelte:head>

{#if loaded}
	<form class="grid max-w-3xl gap-4 p-6" onsubmit={save}>
		<h1 class="text-xl font-semibold">General</h1>
		<Card.Root>
			<Card.Header>
				<Card.Title>AI</Card.Title>
				<Card.Description>The kill switch stops every AI run at once, including runs started by automations.</Card.Description>
			</Card.Header>
			<Card.Content class="grid gap-4">
				<div class="flex items-center gap-2">
					<Switch id="ai" bind:checked={form.ai_enabled} />
					<Label for="ai">AI agents may run</Label>
				</div>
				<div class="grid gap-1">
					<Label for="agent">Default AI agent</Label>
					<select id="agent" class="border-input bg-background h-8 rounded-lg border px-2 text-sm" bind:value={form.default_ai_agent}>
						<option value="">None</option>
						{#each agents as a (a.id)}<option value={a.id}>{a.name}</option>{/each}
					</select>
				</div>
				<div class="grid gap-1">
					<Label for="wi">Workspace instructions</Label>
					<Textarea id="wi" rows={6} bind:value={form.workspace_instructions} placeholder="What your business does, tone, opening hours… Every agent sees this." />
				</div>
			</Card.Content>
		</Card.Root>
		<Card.Root>
			<Card.Header>
				<Card.Title>Copilot</Card.Title>
				<Card.Description>
					Helps your team write replies: suggest, rewrite, translate and summarize, from the ✨ button in the composer. Leave it empty to use the
					default AI agent's model. A fast, cheap model works well here. The AI switch above turns it off too.
				</Card.Description>
			</Card.Header>
			<Card.Content class="grid gap-4 sm:grid-cols-2">
				<div class="grid gap-1">
					<Label for="cp">Provider</Label>
					<select id="cp" class="border-input bg-background h-8 rounded-lg border px-2 text-sm" bind:value={form.copilot_provider}>
						<option value="">Default agent's</option>
						{#each providers as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
					</select>
				</div>
				<div class="grid gap-1">
					<Label for="cm">Model</Label>
					<Input id="cm" bind:value={form.copilot_model} placeholder="claude-haiku-5-5" />
				</div>
			</Card.Content>
		</Card.Root>
		<Card.Root>
			<Card.Header>
				<Card.Title>Voice notes</Card.Title>
				<Card.Description>
					Transcribes customers' voice notes so your team can read them and AI agents can answer them. Needs an OpenAI-compatible provider
					with an /audio/transcriptions API, such as OpenAI (whisper-1, gpt-4o-mini-transcribe) or Groq (whisper-large-v3-turbo).
				</Card.Description>
			</Card.Header>
			<Card.Content class="grid gap-4 sm:grid-cols-2">
				<div class="grid gap-1">
					<Label for="tp">Provider</Label>
					<select id="tp" class="border-input bg-background h-8 rounded-lg border px-2 text-sm" bind:value={form.transcription_provider}>
						<option value="">Off</option>
						{#each compatible as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
					</select>
				</div>
				<div class="grid gap-1">
					<Label for="tm">Model</Label>
					<Input id="tm" bind:value={form.transcription_model} placeholder="whisper-1" disabled={!form.transcription_provider} />
				</div>
			</Card.Content>
		</Card.Root>
		<Button type="submit" class="justify-self-start">Save</Button>
	</form>
{/if}
