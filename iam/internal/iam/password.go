package iam

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"slices"

	"golang.org/x/crypto/argon2"
)

const (
	saltSize = 16
	keySize  = 32
	// Hashes carry their own settings, so raising them later keeps old passwords working.
	hashFormat = "$argon2id$v=19$m=%d,t=%d,p=1$%s"
)

// passwords caps parallel hashes, because each one holds HashMemoryKiB of memory.
type passwords struct {
	memory, passes uint32
	slots          chan struct{}
	decoy          string
}

func newPasswords(config Config) *passwords {
	p := &passwords{
		memory: config.HashMemoryKiB, passes: config.HashPasses,
		slots: make(chan struct{}, config.HashParallelism),
	}
	p.decoy = p.encode(rand.Text())

	return p
}

func (p *passwords) hash(ctx context.Context, password string) (string, error) {
	if err := p.enter(ctx); err != nil {
		return "", err
	}
	defer p.leave()

	return p.encode(password), nil
}

// matches takes as long for an unknown user, whose stored hash is empty, as for a known one.
func (p *passwords) matches(ctx context.Context, password, stored string) (bool, error) {
	if err := p.enter(ctx); err != nil {
		return false, err
	}
	defer p.leave()
	known := stored != ""
	if !known {
		stored = p.decoy
	}
	var memory, passes uint32
	var encoded string
	if _, err := fmt.Sscanf(stored, hashFormat, &memory, &passes, &encoded); err != nil {
		return false, fmt.Errorf("read password hash: %w", err)
	}
	raw, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return false, fmt.Errorf("decode password hash: %w", err)
	}
	key := argon2.IDKey([]byte(password), raw[:saltSize], passes, memory, 1, keySize)

	return subtle.ConstantTimeCompare(key, raw[saltSize:]) == 1 && known, nil
}

func (p *passwords) encode(password string) string {
	salt := make([]byte, saltSize)
	rand.Read(salt)
	key := argon2.IDKey([]byte(password), salt, p.passes, p.memory, 1, keySize)

	return fmt.Sprintf(hashFormat, p.memory, p.passes,
		base64.RawStdEncoding.EncodeToString(slices.Concat(salt, key)))
}

func (p *passwords) enter(ctx context.Context) error {
	select {
	case p.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // callers test for context.Canceled
	}
}

func (p *passwords) leave() { <-p.slots }
