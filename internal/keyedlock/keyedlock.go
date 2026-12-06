// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package keyedlock provides one mutex per key, freed when unused.
package keyedlock

import "sync"

// Locks is a set of mutexes keyed by string. The zero value is ready.
type Locks struct {
	mu      sync.Mutex
	entries map[string]*entry
}

type entry struct {
	mu   sync.Mutex
	refs int
}

// Lock locks key and returns its unlock function.
func (k *Locks) Lock(key string) func() {
	k.mu.Lock()
	if k.entries == nil {
		k.entries = map[string]*entry{}
	}
	e := k.entries[key]
	if e == nil {
		e = &entry{}
		k.entries[key] = e
	}
	e.refs++
	k.mu.Unlock()

	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		k.mu.Lock()
		e.refs--
		if e.refs == 0 {
			delete(k.entries, key)
		}
		k.mu.Unlock()
	}
}

// Len returns the number of keys in use (for tests).
func (k *Locks) Len() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.entries)
}
