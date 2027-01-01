/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

// Package testkeys generates ephemeral signing keys and a matching trust
// anchor for tests. It is only imported from *_test.go files.
package testkeys

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kod/internal/supplychain"

	"gopkg.in/yaml.v3"
)

type Fixture struct {
	Dir             string
	Identity        string
	Scheme          string
	P521Path        string
	P384Path        string
	MLDSA87Path     string
	TrustAnchorPath string
	P521KeyID       string
	P384KeyID       string
	MLDSA87KeyID    string
}

func writePrivateKey(path string, key any) error {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	return os.WriteFile(path, data, 0o600)
}

func publicKeyPEM(publicKey any) (string, string, error) {
	der, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(der)
	id := "sha256:" + hex.EncodeToString(sum[:])
	text := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	return id, text, nil
}

// Generate creates P-521, P-384 and ML-DSA-87 keys plus a trust anchor for
// the requested signature scheme in dir.
func Generate(dir, scheme string) (*Fixture, error) {
	normalized, err := supplychain.NormalizeSignatureAlgorithm(scheme)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f := &Fixture{Dir: dir, Identity: "Kod Test Signer", Scheme: normalized}
	p521, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	if err != nil {
		return nil, err
	}
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, err
	}
	ml, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		return nil, err
	}
	f.P521Path = filepath.Join(dir, "p521.key")
	f.P384Path = filepath.Join(dir, "p384.key")
	f.MLDSA87Path = filepath.Join(dir, "mldsa87.key")
	if err := writePrivateKey(f.P521Path, p521); err != nil {
		return nil, err
	}
	if err := writePrivateKey(f.P384Path, p384); err != nil {
		return nil, err
	}
	if err := writePrivateKey(f.MLDSA87Path, ml); err != nil {
		return nil, err
	}
	p521ID, p521PEM, err := publicKeyPEM(&p521.PublicKey)
	if err != nil {
		return nil, err
	}
	p384ID, p384PEM, err := publicKeyPEM(&p384.PublicKey)
	if err != nil {
		return nil, err
	}
	mlID, mlPEM, err := publicKeyPEM(ml.PublicKey())
	if err != nil {
		return nil, err
	}
	f.P521KeyID, f.P384KeyID, f.MLDSA87KeyID = p521ID, p384ID, mlID
	accepted, err := supplychain.NormalizeSignatureAlgorithm(normalized)
	if err != nil {
		return nil, err
	}
	var algorithms []string
	switch accepted {
	case supplychain.TierBoth:
		algorithms = []string{supplychain.AlgorithmP521, supplychain.AlgorithmMLDSA87}
	case supplychain.TierP521:
		algorithms = []string{supplychain.AlgorithmP521}
	case supplychain.TierP384:
		algorithms = []string{supplychain.AlgorithmP384}
	case supplychain.TierP384MLDSA87:
		algorithms = []string{supplychain.AlgorithmP384, supplychain.AlgorithmMLDSA87}
	}
	now := time.Now().UTC()
	anchor := supplychain.TrustAnchor{
		Format:        supplychain.TrustAnchorFormat,
		FormatVersion: supplychain.TrustAnchorFormatVer,
		Signers: []supplychain.TrustSigner{{
			Identity:   f.Identity,
			ValidFrom:  now.Add(-time.Hour).Format(time.RFC3339),
			ValidUntil: now.Add(24 * time.Hour).Format(time.RFC3339),
			Roles: []supplychain.TrustRole{
				{Name: supplychain.PurposeArchive, AcceptedAlgorithms: algorithms},
				{Name: supplychain.PurposeSBOM, AcceptedAlgorithms: algorithms},
			},
			KeyIDP521:      p521ID,
			PublicKeyP521:  p521PEM,
			KeyIDP384:      p384ID,
			PublicKeyP384:  p384PEM,
			KeyIDMLDSA87:   mlID,
			PublicKeyMLDSA: mlPEM,
		}},
	}
	anchorBytes, err := yaml.Marshal(anchor)
	if err != nil {
		return nil, err
	}
	f.TrustAnchorPath = filepath.Join(dir, "kod-trust-anchor.yaml")
	if err := os.WriteFile(f.TrustAnchorPath, anchorBytes, 0o644); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *Fixture) SetEnv() error {
	if f == nil {
		return fmt.Errorf("nil fixture")
	}
	for key, value := range map[string]string{
		supplychain.EnvSigningIdentity:     f.Identity,
		supplychain.EnvSigningKeyP521File:  f.P521Path,
		supplychain.EnvSigningKeyP384File:  f.P384Path,
		supplychain.EnvSigningKeyMLDSAFile: f.MLDSA87Path,
		supplychain.EnvTrustAnchorFile:     f.TrustAnchorPath,
	} {
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return nil
}

// SetupProcessEnv installs a default test signing/trust-anchor environment for
// the whole test binary and returns a cleanup function.
func SetupProcessEnv(scheme string) (func(), error) {
	dir, err := os.MkdirTemp("", "kod-testkeys-*")
	if err != nil {
		return nil, err
	}
	f, err := Generate(dir, scheme)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	old := map[string]string{}
	keys := []string{
		supplychain.EnvSigningIdentity,
		supplychain.EnvSigningKeyP521File,
		supplychain.EnvSigningKeyP384File,
		supplychain.EnvSigningKeyMLDSAFile,
		supplychain.EnvTrustAnchorFile,
	}
	for _, key := range keys {
		old[key] = os.Getenv(key)
	}
	if err := f.SetEnv(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return func() {
		for _, key := range keys {
			if old[key] == "" {
				_ = os.Unsetenv(key)
			} else {
				_ = os.Setenv(key, old[key])
			}
		}
		_ = os.RemoveAll(dir)
	}, nil
}

// AcceptedAlgorithmsForScheme returns the statement algorithm IDs for a scheme.
func AcceptedAlgorithmsForScheme(scheme string) []string {
	switch strings.TrimSpace(scheme) {
	case supplychain.TierBoth:
		return []string{supplychain.AlgorithmP521, supplychain.AlgorithmMLDSA87}
	case supplychain.TierP521:
		return []string{supplychain.AlgorithmP521}
	case supplychain.TierP384:
		return []string{supplychain.AlgorithmP384}
	case supplychain.TierP384MLDSA87:
		return []string{supplychain.AlgorithmP384, supplychain.AlgorithmMLDSA87}
	default:
		return nil
	}
}
