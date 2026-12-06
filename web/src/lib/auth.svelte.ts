// Reactive sign-in state.
import { pb, type User } from './pb';

class Auth {
	user = $state<User | null>(pb.authStore.record as User | null);
	isAdmin = $derived(this.user?.role === 'admin');

	constructor() {
		pb.authStore.onChange((_token, record) => {
			this.user = record as User | null;
		});
	}

	get valid() {
		return pb.authStore.isValid && this.user?.collectionName === 'users';
	}

	async login(email: string, password: string) {
		await pb.collection('users').authWithPassword(email, password);
	}

	logout() {
		pb.realtime.unsubscribe();
		pb.authStore.clear();
	}

	async refresh() {
		if (!pb.authStore.isValid) return;
		try {
			await pb.collection('users').authRefresh();
		} catch {
			this.logout();
		}
	}
}

export const auth = new Auth();
