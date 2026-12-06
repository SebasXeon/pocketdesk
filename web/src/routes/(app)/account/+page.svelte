<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import { pb, errorMessage } from '#lib/pb.js';
	import { auth } from '#lib/auth.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as Card from '#lib/components/ui/card/index.js';

	let profile = $state({ name: auth.user?.name ?? '', available: auth.user?.available ?? true });
	let pw = $state({ oldPassword: '', password: '' });

	async function saveProfile(e: SubmitEvent) {
		e.preventDefault();
		if (!auth.user) return;
		try {
			await pb.collection('users').update(auth.user.id, $state.snapshot(profile));
			await auth.refresh();
			toast.success('Saved');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function changePassword(e: SubmitEvent) {
		e.preventDefault();
		if (!auth.user) return;
		try {
			await pb.collection('users').update(auth.user.id, { ...pw, passwordConfirm: pw.password });
			// Changing the password invalidates the session.
			auth.logout();
			toast.success('Password changed. Sign in again.');
			goto('/login');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>Account · PocketDesk</title></svelte:head>

<div class="grid max-w-xl gap-4 p-6">
	<h1 class="text-xl font-semibold">Account</h1>
	<Card.Root>
		<Card.Header><Card.Title>Profile</Card.Title><Card.Description>{auth.user?.email} · {auth.user?.role}</Card.Description></Card.Header>
		<Card.Content>
			<form class="grid gap-3" onsubmit={saveProfile}>
				<div class="grid gap-1"><Label for="n">Name</Label><Input id="n" bind:value={profile.name} /></div>
				<div class="flex items-center gap-2"><Switch id="av" bind:checked={profile.available} /><Label for="av">Available for new conversations</Label></div>
				<Button type="submit" class="justify-self-start">Save</Button>
			</form>
		</Card.Content>
	</Card.Root>
	<Card.Root>
		<Card.Header><Card.Title>Password</Card.Title></Card.Header>
		<Card.Content>
			<form class="grid gap-3" onsubmit={changePassword}>
				<div class="grid gap-1"><Label for="o">Current password</Label><Input id="o" type="password" autocomplete="current-password" required bind:value={pw.oldPassword} /></div>
				<div class="grid gap-1"><Label for="p">New password</Label><Input id="p" type="password" autocomplete="new-password" minlength={8} required bind:value={pw.password} /></div>
				<Button type="submit" class="justify-self-start">Change password</Button>
			</form>
		</Card.Content>
	</Card.Root>
</div>
