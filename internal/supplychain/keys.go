/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package supplychain

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
)

const (
	EnvSigningIdentity     = "KOD_SIGNING_IDENTITY"
	EnvSigningKeyP521File  = "KOD_SIGNING_KEY_P521_FILE"
	EnvSigningKeyP384File  = "KOD_SIGNING_KEY_P384_FILE"
	EnvSigningKeyMLDSAFile = "KOD_SIGNING_KEY_MLDSA87_FILE"
	EnvTrustAnchorFile     = "KOD_TRUST_ANCHOR_FILE"
)

type SigningKeys struct {
	Identity     string
	Scheme       string
	P521         *ecdsa.PrivateKey
	P384         *ecdsa.PrivateKey
	MLDSA87      *mldsa.PrivateKey
	KeyIDP521    string
	KeyIDP384    string
	KeyIDMLDSA87 string
	P521Path     string
	P384Path     string
	MLDSA87Path  string
}

// PrepareSigning validates the requested signature algorithm, loads the
// required unencrypted PKCS#8 key files from the environment, and probes the
// installed OpenSSL CLI before any output is produced.
func PrepareSigning(scheme string) (*SigningKeys, error) {
	normalized, err := NormalizeSignatureAlgorithm(scheme)
	if err != nil {
		return nil, err
	}
	keys, err := LoadSigningKeysFromEnv(normalized)
	if err != nil {
		return nil, err
	}
	if err := ProbeOpenSSL(normalized); err != nil {
		return nil, err
	}
	return keys, nil
}

func LoadSigningKeysFromEnv(scheme string) (*SigningKeys, error) {
	normalized, err := NormalizeSignatureAlgorithm(scheme)
	if err != nil {
		return nil, err
	}
	identity := strings.TrimSpace(os.Getenv(EnvSigningIdentity))
	if identity == "" {
		return nil, fmt.Errorf("signing identity is not configured: set %s", EnvSigningIdentity)
	}
	keys := &SigningKeys{Identity: identity, Scheme: normalized}
	algorithms, err := requiredAlgorithmsForTier(normalized)
	if err != nil {
		return nil, err
	}
	for _, algorithm := range algorithms {
		switch algorithm {
		case AlgorithmP521:
			path := strings.TrimSpace(os.Getenv(EnvSigningKeyP521File))
			if path == "" {
				return nil, fmt.Errorf("signing keys for scheme %q are not configured: set %s to an unencrypted PKCS#8 PEM key file path", normalized, EnvSigningKeyP521File)
			}
			key, err := loadP521PrivateKeyFile(path)
			if err != nil {
				return nil, err
			}
			keyID, err := keyIDForPublicKey(&key.PublicKey)
			if err != nil {
				return nil, err
			}
			keys.P521 = key
			keys.P521Path = path
			keys.KeyIDP521 = keyID
		case AlgorithmP384:
			path := strings.TrimSpace(os.Getenv(EnvSigningKeyP384File))
			if path == "" {
				return nil, fmt.Errorf("signing keys for scheme %q are not configured: set %s to an unencrypted PKCS#8 PEM key file path", normalized, EnvSigningKeyP384File)
			}
			key, err := loadP384PrivateKeyFile(path)
			if err != nil {
				return nil, err
			}
			keyID, err := keyIDForPublicKey(&key.PublicKey)
			if err != nil {
				return nil, err
			}
			keys.P384 = key
			keys.P384Path = path
			keys.KeyIDP384 = keyID
		case AlgorithmMLDSA87:
			path := strings.TrimSpace(os.Getenv(EnvSigningKeyMLDSAFile))
			if path == "" {
				return nil, fmt.Errorf("signing keys for scheme %q are not configured: set %s to an unencrypted PKCS#8 PEM key file path", normalized, EnvSigningKeyMLDSAFile)
			}
			key, err := loadMLDSA87PrivateKeyFile(path)
			if err != nil {
				return nil, err
			}
			keyID, err := keyIDForPublicKey(key.PublicKey())
			if err != nil {
				return nil, err
			}
			keys.MLDSA87 = key
			keys.MLDSA87Path = path
			keys.KeyIDMLDSA87 = keyID
		}
	}
	return keys, nil
}

func loadPKCS8PrivateKeyFile(path string) (any, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("reading signing key path %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("signing key path %s is not a regular file", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("signing key file %s must not be accessible by group or others (use mode 0600)", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading signing key file %s: %w", path, err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("signing key file %s is not PEM", path)
	}
	if block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("signing key file %s must contain an unencrypted PKCS#8 PRIVATE KEY block", path)
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parsing PKCS#8 signing key %s: %w", path, err)
	}
	return key, nil
}

func loadP521PrivateKeyFile(path string) (*ecdsa.PrivateKey, error) {
	key, err := loadPKCS8PrivateKeyFile(path)
	if err != nil {
		return nil, err
	}
	ecKey, ok := key.(*ecdsa.PrivateKey)
	if !ok || ecKey.Curve != elliptic.P521() {
		return nil, fmt.Errorf("P-521 signing key %s is not an ECDSA P-521 key", path)
	}
	return ecKey, nil
}

func loadP384PrivateKeyFile(path string) (*ecdsa.PrivateKey, error) {
	key, err := loadPKCS8PrivateKeyFile(path)
	if err != nil {
		return nil, err
	}
	ecKey, ok := key.(*ecdsa.PrivateKey)
	if !ok || ecKey.Curve != elliptic.P384() {
		return nil, fmt.Errorf("P-384 signing key %s is not an ECDSA P-384 key", path)
	}
	return ecKey, nil
}

func loadMLDSA87PrivateKeyFile(path string) (*mldsa.PrivateKey, error) {
	key, err := loadPKCS8PrivateKeyFile(path)
	if err != nil {
		return nil, err
	}
	mlKey, ok := key.(*mldsa.PrivateKey)
	if !ok || mlKey.PublicKey().Parameters().PublicKeySize() != mldsa.MLDSA87().PublicKeySize() {
		return nil, fmt.Errorf("ML-DSA signing key %s is not an ML-DSA-87 key", path)
	}
	return mlKey, nil
}

func keyIDForPublicKey(publicKey any) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		return "", fmt.Errorf("encoding public key: %w", err)
	}
	sum := sha256.Sum256(der)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func encodePublicKeyPEM(publicKey any) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		return "", fmt.Errorf("encoding public key: %w", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}

func parseP521PublicKeyPEM(text string) (*ecdsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != "PUBLIC KEY" {
		return nil, fmt.Errorf("P-521 public key must be a PEM PUBLIC KEY block")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parsing P-521 public key: %w", err)
	}
	ecKey, ok := key.(*ecdsa.PublicKey)
	if !ok || ecKey.Curve != elliptic.P521() {
		return nil, fmt.Errorf("public key is not ECDSA P-521")
	}
	return ecKey, nil
}

func parseP384PublicKeyPEM(text string) (*ecdsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != "PUBLIC KEY" {
		return nil, fmt.Errorf("P-384 public key must be a PEM PUBLIC KEY block")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parsing P-384 public key: %w", err)
	}
	ecKey, ok := key.(*ecdsa.PublicKey)
	if !ok || ecKey.Curve != elliptic.P384() {
		return nil, fmt.Errorf("public key is not ECDSA P-384")
	}
	return ecKey, nil
}

func parseMLDSA87PublicKeyPEM(text string) (*mldsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != "PUBLIC KEY" {
		return nil, fmt.Errorf("ML-DSA-87 public key must be a PEM PUBLIC KEY block")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parsing ML-DSA-87 public key: %w", err)
	}
	mlKey, ok := key.(*mldsa.PublicKey)
	if !ok || mlKey.Parameters().PublicKeySize() != mldsa.MLDSA87().PublicKeySize() {
		return nil, fmt.Errorf("public key is not ML-DSA-87")
	}
	return mlKey, nil
}
