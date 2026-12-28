package oidcop

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"sync"
	"time"
)

// grant is what an authorization code or an access token stands for.
type grant struct {
	accountID int64
	// nonce and challenge belong to the authorization request a code came
	// from. An access token carries neither.
	nonce     string
	challenge string
	// since is when the person signed in to Headboard, zero when unknown.
	since   time.Time
	expires time.Time
	// seq orders the grants of a table by when they were stored.
	seq uint64
}

// table holds live codes or tokens in memory, keyed by the SHA-256 of the
// secret a caller presents: the secret itself is never kept. Memory is enough
// because Headboard is one process and a grant lives for seconds; a restart
// only ends sign-ins that were in flight.
type table struct {
	mu  sync.Mutex
	m   map[[sha256.Size]byte]grant
	ttl time.Duration
	max int
	now func() time.Time
	seq uint64
	// perAccount, when above zero, is how many live grants one account may
	// hold. A new one then replaces that account's oldest, so an account that
	// asks again and again costs only itself.
	perAccount int
}

func newTable(ttl time.Duration, max int, now func() time.Time) *table {
	return &table{m: map[[sha256.Size]byte]grant{}, ttl: ttl, max: max, now: now}
}

// put stores g for the table's lifetime and returns the secret that redeems it.
func (t *table) put(g grant) string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand does not fail on a working system; without it no
		// secret can be made, and a guessable one must never be issued.
		panic("oidcop: no randomness: " + err.Error())
	}
	secret := base64.RawURLEncoding.EncodeToString(b)

	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	g.expires = now.Add(t.ttl)

	t.seq++
	g.seq = t.seq

	if t.perAccount > 0 {
		t.trimAccountLocked(g.accountID)
	}

	if len(t.m) >= t.max {
		t.evictLocked(now)
	}

	t.m[sha256.Sum256([]byte(secret))] = g

	return secret
}

// trimAccountLocked removes an account's oldest grants until it holds fewer
// than perAccount, leaving room for the one about to be stored.
func (t *table) trimAccountLocked(accountID int64) {
	for {
		var (
			oldest    [sha256.Size]byte
			oldestSeq uint64
			held      int
		)

		for k, g := range t.m {
			if g.accountID != accountID {
				continue
			}

			if held == 0 || g.seq < oldestSeq {
				oldest, oldestSeq = k, g.seq
			}
			held++
		}

		if held < t.perAccount {
			return
		}

		delete(t.m, oldest)
	}
}

// evictLocked makes room: everything expired goes, and if the table is still
// full, the entry that expires soonest.
func (t *table) evictLocked(now time.Time) {
	var (
		oldest    [sha256.Size]byte
		oldestAt  time.Time
		hasOldest bool
	)

	for k, g := range t.m {
		if !g.expires.After(now) {
			delete(t.m, k)

			continue
		}

		if !hasOldest || g.expires.Before(oldestAt) {
			oldest, oldestAt, hasOldest = k, g.expires, true
		}
	}

	if len(t.m) >= t.max && hasOldest {
		delete(t.m, oldest)
	}
}

// take redeems a secret once: it is removed whether or not it was still good.
func (t *table) take(secret string) (grant, bool) {
	key := sha256.Sum256([]byte(secret))

	t.mu.Lock()
	defer t.mu.Unlock()

	g, ok := t.m[key]
	delete(t.m, key)

	return g, ok && g.expires.After(t.now())
}

// get reads a secret that may be presented more than once.
func (t *table) get(secret string) (grant, bool) {
	key := sha256.Sum256([]byte(secret))

	t.mu.Lock()
	defer t.mu.Unlock()

	g, ok := t.m[key]
	if ok && !g.expires.After(t.now()) {
		delete(t.m, key)

		return grant{}, false
	}

	return g, ok
}

func (t *table) len() int {
	t.mu.Lock()
	defer t.mu.Unlock()

	return len(t.m)
}

func subject(accountID int64) string { return strconv.FormatInt(accountID, 10) }
