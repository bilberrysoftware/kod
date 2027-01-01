/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package supplychain

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const openSSLSigningHint = "supported signing schemes are p521+ml-dsa87 (default), p521, p384 and p384+ml-dsa87; pass --signature-algorithm to choose an alternate supported scheme"

func findOpenSSL() (string, error) {
	path, err := exec.LookPath("openssl")
	if err != nil {
		return "", fmt.Errorf("OpenSSL CLI is required for package signing but was not found on PATH; %s", openSSLSigningHint)
	}
	return path, nil
}

func runOpenSSL(path string, args ...string) ([]byte, error) {
	cmd := exec.Command(path, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("OpenSSL command failed: %s", detail)
	}
	return stdout.Bytes(), nil
}

func writeProbeKeyPair(dir, name string, privateKey any, publicKey any) (string, string, error) {
	privateDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return "", "", fmt.Errorf("marshalling %s probe private key: %w", name, err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		return "", "", fmt.Errorf("marshalling %s probe public key: %w", name, err)
	}
	privatePath := filepath.Join(dir, name+".key")
	publicPath := filepath.Join(dir, name+".pub")
	privatePEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER})
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})
	if err := os.WriteFile(privatePath, privatePEM, 0o600); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(publicPath, publicPEM, 0o644); err != nil {
		return "", "", err
	}
	return privatePath, publicPath, nil
}

// ProbeOpenSSL checks that the installed OpenSSL CLI can actually sign and
// verify with every algorithm required by the requested scheme. It uses
// throwaway keys in a private temporary directory and never relies on a
// version string alone.
func ProbeOpenSSL(scheme string) error {
	normalized, err := NormalizeSignatureAlgorithm(scheme)
	if err != nil {
		return err
	}
	opensslPath, err := findOpenSSL()
	if err != nil {
		return err
	}
	algorithms, err := requiredAlgorithmsForTier(normalized)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "kod-openssl-probe-*")
	if err != nil {
		return fmt.Errorf("creating OpenSSL probe directory: %w", err)
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	messagePath := filepath.Join(dir, "probe-message")
	if err := os.WriteFile(messagePath, []byte("kod openssl signing capability probe\n"), 0o600); err != nil {
		return err
	}
	for _, algorithm := range algorithms {
		if err := probeOpenSSLAlgorithm(opensslPath, dir, messagePath, algorithm); err != nil {
			return fmt.Errorf("OpenSSL CLI does not support signing scheme %q (algorithm %s): %w; %s", normalized, algorithm, err, openSSLSigningHint)
		}
	}
	return nil
}

func probeOpenSSLAlgorithm(opensslPath, dir, messagePath, algorithm string) error {
	var privatePath, publicPath, signaturePath string
	var signArgs, verifyArgs []string
	switch algorithm {
	case AlgorithmP521:
		key, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
		if err != nil {
			return err
		}
		privatePath, publicPath, err = writeProbeKeyPair(dir, "p521", key, &key.PublicKey)
		if err != nil {
			return err
		}
		signaturePath = filepath.Join(dir, "p521.sig")
		signArgs = []string{"dgst", "-sha512", "-sign", privatePath, "-out", signaturePath, messagePath}
		verifyArgs = []string{"dgst", "-sha512", "-verify", publicPath, "-signature", signaturePath, messagePath}
	case AlgorithmP384:
		key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		if err != nil {
			return err
		}
		privatePath, publicPath, err = writeProbeKeyPair(dir, "p384", key, &key.PublicKey)
		if err != nil {
			return err
		}
		signaturePath = filepath.Join(dir, "p384.sig")
		signArgs = []string{"dgst", "-sha384", "-sign", privatePath, "-out", signaturePath, messagePath}
		verifyArgs = []string{"dgst", "-sha384", "-verify", publicPath, "-signature", signaturePath, messagePath}
	case AlgorithmMLDSA87:
		key, err := mldsa.GenerateKey(mldsa.MLDSA87())
		if err != nil {
			return err
		}
		privatePath, publicPath, err = writeProbeKeyPair(dir, "mldsa87", key, key.PublicKey())
		if err != nil {
			return err
		}
		signaturePath = filepath.Join(dir, "mldsa87.sig")
		signArgs = []string{"pkeyutl", "-sign", "-rawin", "-inkey", privatePath, "-in", messagePath, "-out", signaturePath}
		verifyArgs = []string{"pkeyutl", "-verify", "-rawin", "-pubin", "-inkey", publicPath, "-in", messagePath, "-sigfile", signaturePath}
	default:
		return fmt.Errorf("unsupported algorithm %q", algorithm)
	}
	if _, err := runOpenSSL(opensslPath, signArgs...); err != nil {
		return err
	}
	if _, err := runOpenSSL(opensslPath, verifyArgs...); err != nil {
		return err
	}
	return nil
}

func signCanonicalWithOpenSSL(scheme string, canonical []byte, keys *SigningKeys) ([]Signature, error) {
	if keys == nil {
		return nil, fmt.Errorf("signing keys are required")
	}
	normalized, err := NormalizeSignatureAlgorithm(scheme)
	if err != nil {
		return nil, err
	}
	algorithms, err := requiredAlgorithmsForTier(normalized)
	if err != nil {
		return nil, err
	}
	opensslPath, err := findOpenSSL()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "kod-openssl-sign-*")
	if err != nil {
		return nil, fmt.Errorf("creating OpenSSL signing directory: %w", err)
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	messagePath := filepath.Join(dir, "canonical-statement")
	if err := os.WriteFile(messagePath, canonical, 0o600); err != nil {
		return nil, err
	}
	signatures := make([]Signature, 0, len(algorithms))
	for _, algorithm := range algorithms {
		signaturePath := filepath.Join(dir, algorithm+".sig")
		var keyID string
		switch algorithm {
		case AlgorithmP521:
			if keys.P521Path == "" {
				return nil, fmt.Errorf("P-521 signing key file is not configured; set %s", EnvSigningKeyP521File)
			}
			keyID = keys.KeyIDP521
			if _, err := runOpenSSL(opensslPath, "dgst", "-sha512", "-sign", keys.P521Path, "-out", signaturePath, messagePath); err != nil {
				return nil, fmt.Errorf("signing with OpenSSL P-521: %w", err)
			}
		case AlgorithmP384:
			if keys.P384Path == "" {
				return nil, fmt.Errorf("P-384 signing key file is not configured; set %s", EnvSigningKeyP384File)
			}
			keyID = keys.KeyIDP384
			if _, err := runOpenSSL(opensslPath, "dgst", "-sha384", "-sign", keys.P384Path, "-out", signaturePath, messagePath); err != nil {
				return nil, fmt.Errorf("signing with OpenSSL P-384: %w", err)
			}
		case AlgorithmMLDSA87:
			if keys.MLDSA87Path == "" {
				return nil, fmt.Errorf("ML-DSA-87 signing key file is not configured; set %s", EnvSigningKeyMLDSAFile)
			}
			keyID = keys.KeyIDMLDSA87
			if _, err := runOpenSSL(opensslPath, "pkeyutl", "-sign", "-rawin", "-inkey", keys.MLDSA87Path, "-in", messagePath, "-out", signaturePath); err != nil {
				return nil, fmt.Errorf("signing with OpenSSL ML-DSA-87: %w", err)
			}
		default:
			return nil, fmt.Errorf("unsupported signature algorithm %q", algorithm)
		}
		signatureBytes, err := os.ReadFile(signaturePath)
		if err != nil {
			return nil, fmt.Errorf("reading %s signature: %w", algorithm, err)
		}
		if len(signatureBytes) == 0 {
			return nil, fmt.Errorf("OpenSSL produced an empty %s signature", algorithm)
		}
		signatures = append(signatures, Signature{
			Algorithm: algorithm,
			KeyID:     keyID,
			Signature: base64.StdEncoding.EncodeToString(signatureBytes),
		})
	}
	return signatures, nil
}
