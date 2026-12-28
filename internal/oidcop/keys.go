package oidcop

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/jemang/headboard/internal/store"
)

// signingKey is a stored key, opened.
type signingKey struct {
	kid    string
	sealed string
	key    *rsa.PrivateKey
}

// sealKeyFor derives the key that seals signing keys at rest from the client
// secret, which lives only in the environment. A copy of the database alone
// therefore cannot sign a token.
func sealKeyFor(clientSecret string) []byte {
	key, err := hkdf.Key(sha256.New, []byte(clientSecret), nil, "headboard oidc signing key", 32)
	if err != nil {
		// Only an impossible length makes this fail.
		panic("oidcop: deriving the seal key: " + err.Error())
	}

	return key
}

func sealKeyBytes(sealKey, plain []byte) (string, error) {
	block, err := aes.NewCipher(sealKey)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}

	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, plain, nil)), nil
}

// openKey opens a stored key. It fails for a key sealed under another secret.
func openKey(sealKey []byte, sealed string) (*rsa.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(sealKey)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	if len(raw) < gcm.NonceSize() {
		return nil, errors.New("sealed key is too short")
	}

	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return nil, err
	}

	parsed, err := x509.ParsePKCS8PrivateKey(plain)
	if err != nil {
		return nil, err
	}

	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("stored key is not an RSA key")
	}

	return key, nil
}

// NewSigningKey makes a signing key, sealed for the store under clientSecret.
func NewSigningKey(clientSecret string, now time.Time) (store.OIDCKey, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return store.OIDCKey{}, fmt.Errorf("generating a signing key: %w", err)
	}

	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return store.OIDCKey{}, fmt.Errorf("encoding the signing key: %w", err)
	}

	sealed, err := sealKeyBytes(sealKeyFor(clientSecret), der)
	if err != nil {
		return store.OIDCKey{}, fmt.Errorf("sealing the signing key: %w", err)
	}

	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return store.OIDCKey{}, fmt.Errorf("naming the signing key: %w", err)
	}

	return store.OIDCKey{KID: hex.EncodeToString(id), Sealed: sealed, CreatedAt: now.UTC()}, nil
}

// signingKeys returns the usable keys, newest first: the first signs, all are
// published. They are read from the store every time, so a key added by the
// rotate command is used without a restart. A key that does not open (it was
// sealed under an earlier client secret) is skipped. With none left, one is
// made.
func (p *Provider) signingKeys(ctx context.Context) ([]signingKey, error) {
	p.keyMu.Lock()
	defer p.keyMu.Unlock()

	stored, err := p.keys.OIDCKeys(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]signingKey, 0, len(stored))
	seen := make(map[string]signingKey, len(stored))

	for _, k := range stored {
		cached, ok := p.keyCache[k.KID]
		if !ok || cached.sealed != k.Sealed {
			key, err := openKey(p.sealKey, k.Sealed)
			if err != nil {
				continue
			}

			cached = signingKey{kid: k.KID, sealed: k.Sealed, key: key}
		}

		seen[k.KID] = cached
		out = append(out, cached)
	}

	p.keyCache = seen

	if len(out) > 0 {
		return out, nil
	}

	fresh, err := NewSigningKey(p.cfg.ClientSecret, p.cfg.Now())
	if err != nil {
		return nil, err
	}

	if err := p.keys.AddOIDCKey(ctx, fresh); err != nil {
		return nil, err
	}

	key, err := openKey(p.sealKey, fresh.Sealed)
	if err != nil {
		return nil, err
	}

	made := signingKey{kid: fresh.KID, sealed: fresh.Sealed, key: key}
	p.keyCache[made.kid] = made
	p.log.Info("oidc provider: created a signing key", "kid", made.kid)

	return []signingKey{made}, nil
}

// sign makes a compact RS256 JWT with the newest key.
func (p *Provider) sign(ctx context.Context, payload map[string]any) (string, error) {
	keys, err := p.signingKeys(ctx)
	if err != nil {
		return "", err
	}

	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: keys[0].key, KeyID: keys[0].kid}},
		(&jose.SignerOptions{}).WithType("JWT"),
	)
	if err != nil {
		return "", err
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	signed, err := signer.Sign(raw)
	if err != nil {
		return "", err
	}

	return signed.CompactSerialize()
}

// jwks publishes the public half of every usable key.
func (p *Provider) jwks(w http.ResponseWriter, r *http.Request) {
	keys, err := p.signingKeys(r.Context())
	if err != nil {
		p.log.Error("oidc provider: reading signing keys", "err", err)
		http.Error(w, "signing keys are not available", http.StatusInternalServerError)

		return
	}

	set := jose.JSONWebKeySet{}
	for _, k := range keys {
		set.Keys = append(set.Keys, jose.JSONWebKey{Key: &k.key.PublicKey, KeyID: k.kid, Algorithm: string(jose.RS256), Use: "sig"})
	}

	writeJSON(w, http.StatusOK, set)
}
