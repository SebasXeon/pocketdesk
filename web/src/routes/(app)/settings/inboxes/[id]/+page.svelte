<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import Copy from '@lucide/svelte/icons/copy';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import type { Inbox } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as AlertDialog from '#lib/components/ui/alert-dialog/index.js';

	const id = $derived(page.params.id ?? '');
	let inbox = $state<Inbox | null>(null);
	let form = $state({ name: '', enabled: true, phone_number_id: '', waba_id: '', api_version: '', display_phone: '' });
	let secretSet = $state<Record<string, boolean>>({});
	let secrets = $state({ access_token: '', app_secret: '', verify_token: '' });
	let publicURL = $state('');
	let busy = $state('');

	const callbackURL = $derived((publicURL || window.location.origin) + '/webhooks/whatsapp/' + id);

	$effect(() => {
		const iid = id;
		(async () => {
			try {
				const r = await pb.collection('inboxes').getOne<Inbox>(iid);
				inbox = r;
				form = {
					name: r.name,
					enabled: r.enabled,
					phone_number_id: r.phone_number_id,
					waba_id: r.waba_id,
					api_version: r.api_version,
					display_phone: r.display_phone
				};
				secretSet = await pd<Record<string, boolean>>(`/secrets/inboxes/${iid}`);
				const cfg = await pd<{ public_url: string }>('/config');
				publicURL = cfg.public_url;
			} catch (err) {
				toast.error(errorMessage(err));
			}
		})();
	});

	async function save(e: SubmitEvent) {
		e.preventDefault();
		try {
			inbox = await pb.collection('inboxes').update<Inbox>(id, $state.snapshot(form));
			const changed = Object.fromEntries(Object.entries(secrets).filter(([, v]) => v.trim() !== ''));
			if (Object.keys(changed).length) {
				secretSet = await pd<Record<string, boolean>>(`/secrets/inboxes/${id}`, { method: 'PUT', body: changed });
				secrets = { access_token: '', app_secret: '', verify_token: '' };
			}
			toast.success('Inbox saved');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	function generateVerifyToken() {
		const b = new Uint8Array(18);
		crypto.getRandomValues(b);
		secrets.verify_token = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
	}

	async function run(name: string, path: string, ok: (r: Record<string, unknown>) => string) {
		busy = name;
		try {
			const r = await pd<Record<string, unknown>>(`/inboxes/${id}/${path}`, { method: 'POST' });
			toast.success(ok(r));
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			busy = '';
		}
	}

	async function remove() {
		try {
			await pb.collection('inboxes').delete(id);
			goto('/settings/inboxes');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	function copy(text: string) {
		navigator.clipboard.writeText(text).then(() => toast.success('Copied'));
	}

	const secretFields = [
		{ key: 'access_token', label: 'Access token', hint: 'A permanent system-user token with whatsapp_business_messaging.' },
		{ key: 'app_secret', label: 'App secret', hint: 'Used to check the signature of every webhook delivery.' },
		{ key: 'verify_token', label: 'Verify token', hint: 'Any random string; Meta echoes it when you register the webhook.' }
	] as const;
</script>

<svelte:head><title>{inbox?.name ?? 'Inbox'} · PocketDesk</title></svelte:head>

{#if inbox}
	<div class="grid max-w-3xl gap-4 p-6">
		<div class="flex items-center gap-2">
			<h1 class="text-xl font-semibold">{inbox.name}</h1>
			{#if inbox.auth_error}<Badge variant="destructive">Meta rejected the token; set a new one</Badge>{/if}
		</div>

		<Card.Root>
			<Card.Header>
				<Card.Title>Webhook</Card.Title>
				<Card.Description>In your Meta app, set this callback URL and the verify token below, then subscribe to the messages field. Or save the token here and use Subscribe.</Card.Description>
			</Card.Header>
			<Card.Content class="grid gap-2">
				<div class="flex gap-2">
					<Input readonly value={callbackURL} class="font-mono text-xs" />
					<Button variant="outline" size="icon" aria-label="Copy callback URL" onclick={() => copy(callbackURL)}><Copy /></Button>
				</div>
				{#if !publicURL}
					<p class="text-warning text-xs">PD_PUBLIC_URL is not set, so this uses the address in your browser. Meta needs a public HTTPS address.</p>
				{/if}
				<div class="flex flex-wrap gap-2">
					<Button size="sm" variant="outline" disabled={busy !== ''} onclick={() => run('test', 'test', () => 'Meta accepted the credentials')}>Test credentials</Button>
					<Button size="sm" variant="outline" disabled={busy !== ''} onclick={() => run('sub', 'subscribe', () => 'Webhook subscribed')}>Subscribe webhook</Button>
					<Button size="sm" variant="outline" disabled={busy !== ''} onclick={() => run('sync', 'templates/sync', (r) => `${r.templates} templates synced`)}>Sync templates</Button>
				</div>
			</Card.Content>
		</Card.Root>

		<Card.Root>
			<Card.Header><Card.Title>Settings</Card.Title></Card.Header>
			<Card.Content>
				<form class="grid gap-3" onsubmit={save}>
					<div class="flex items-center gap-2"><Switch id="en" bind:checked={form.enabled} /><Label for="en">Enabled</Label></div>
					<div class="grid gap-1"><Label for="name">Name</Label><Input id="name" required bind:value={form.name} /></div>
					<div class="grid gap-3 sm:grid-cols-2">
						<div class="grid gap-1"><Label for="pn">Phone number ID</Label><Input id="pn" required bind:value={form.phone_number_id} /></div>
						<div class="grid gap-1"><Label for="waba">WhatsApp Business Account ID</Label><Input id="waba" bind:value={form.waba_id} /></div>
						<div class="grid gap-1"><Label for="dp">Display phone</Label><Input id="dp" bind:value={form.display_phone} placeholder="+1 555 000 1111" /></div>
						<div class="grid gap-1"><Label for="v">Graph API version</Label><Input id="v" bind:value={form.api_version} placeholder="v26.0" /></div>
					</div>
					{#each secretFields as f (f.key)}
						<div class="grid gap-1">
							<Label for={f.key}>
								{f.label}
								{#if secretSet[f.key]}<Badge variant="secondary" class="ml-1">set</Badge>{:else}<Badge variant="outline" class="ml-1">not set</Badge>{/if}
							</Label>
							<div class="flex gap-2">
								<Input id={f.key} type="password" autocomplete="off" bind:value={secrets[f.key]} placeholder={secretSet[f.key] ? 'Leave empty to keep the current value' : ''} />
								{#if f.key === 'verify_token'}<Button type="button" variant="outline" onclick={generateVerifyToken}>Generate</Button>{/if}
							</div>
							{#if f.key === 'verify_token' && secrets.verify_token}
								<p class="text-muted-foreground text-xs">Copy it now: <code class="select-all">{secrets.verify_token}</code>. After saving it is never shown again.</p>
							{/if}
							<p class="text-muted-foreground text-xs">{f.hint}</p>
						</div>
					{/each}
					<Button type="submit" class="justify-self-start">Save</Button>
				</form>
			</Card.Content>
		</Card.Root>

		<Card.Root class="border-destructive/40">
			<Card.Header>
				<Card.Title>Delete inbox</Card.Title>
				<Card.Description>Deletes its conversations and messages too.</Card.Description>
			</Card.Header>
			<Card.Content>
				<AlertDialog.Root>
					<AlertDialog.Trigger>
						{#snippet child({ props })}<Button {...props} variant="destructive">Delete inbox</Button>{/snippet}
					</AlertDialog.Trigger>
					<AlertDialog.Content>
						<AlertDialog.Header>
							<AlertDialog.Title>Delete {inbox.name}?</AlertDialog.Title>
							<AlertDialog.Description>All its conversations and messages are deleted. This cannot be undone.</AlertDialog.Description>
						</AlertDialog.Header>
						<AlertDialog.Footer>
							<AlertDialog.Cancel>Cancel</AlertDialog.Cancel>
							<AlertDialog.Action onclick={remove}>Delete</AlertDialog.Action>
						</AlertDialog.Footer>
					</AlertDialog.Content>
				</AlertDialog.Root>
			</Card.Content>
		</Card.Root>
	</div>
{:else}
	<p class="text-muted-foreground p-6 text-sm">Loading…</p>
{/if}
