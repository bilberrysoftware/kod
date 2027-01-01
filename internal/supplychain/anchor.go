/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package supplychain

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/mldsa"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	TrustAnchorFormat    = "kod-trust-anchor"
	TrustAnchorFormatVer = "1"
)

type TrustRole struct {
	Name               string   `yaml:"name"`
	AcceptedAlgorithms []string `yaml:"acceptedAlgorithms"`
}

type TrustSigner struct {
	Identity       string      `yaml:"identity"`
	ValidFrom      string      `yaml:"validFrom"`
	ValidUntil     string      `yaml:"validUntil"`
	Roles          []TrustRole `yaml:"roles"`
	KeyIDP521      string      `yaml:"keyIdP521,omitempty"`
	PublicKeyP521  string      `yaml:"publicKeyP521,omitempty"`
	KeyIDP384      string      `yaml:"keyIdP384,omitempty"`
	PublicKeyP384  string      `yaml:"publicKeyP384,omitempty"`
	KeyIDMLDSA87   string      `yaml:"keyIdMLDSA87,omitempty"`
	PublicKeyMLDSA string      `yaml:"publicKeyMLDSA87,omitempty"`

	p521Key  *ecdsa.PublicKey
	p384Key  *ecdsa.PublicKey
	mlKey    *mldsa.PublicKey
	fromTime time.Time
	toTime   time.Time
}

type TrustAnchor struct {
	Format        string        `yaml:"format"`
	FormatVersion string        `yaml:"formatVersion"`
	Signers       []TrustSigner `yaml:"signers"`
}

func LoadTrustAnchor(path string) (*TrustAnchor, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading trust anchor %s: %w", path, err)
	}
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, fmt.Errorf("parsing trust anchor YAML: %w", err)
	}
	if err := rejectDuplicateYAMLKeys(&node); err != nil {
		return nil, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var anchor TrustAnchor
	if err := decoder.Decode(&anchor); err != nil {
		return nil, fmt.Errorf("parsing trust anchor: %w", err)
	}
	if err := validateTrustAnchor(&anchor); err != nil {
		return nil, err
	}
	return &anchor, nil
}

func rejectDuplicateYAMLKeys(node *yaml.Node) error {
	if node == nil {
		return nil
	}
	if node.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i].Value
			if seen[key] {
				return fmt.Errorf("duplicate YAML key %q", key)
			}
			seen[key] = true
			if err := rejectDuplicateYAMLKeys(node.Content[i+1]); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range node.Content {
		if err := rejectDuplicateYAMLKeys(child); err != nil {
			return err
		}
	}
	return nil
}

func tierForAlgorithms(algorithms []string) (string, error) {
	for _, tier := range SupportedSignatureAlgorithms {
		required, err := requiredAlgorithmsForTier(tier)
		if err == nil && sameStringSet(algorithms, required) {
			return tier, nil
		}
	}
	return "", fmt.Errorf("acceptedAlgorithms must be one of the supported sets %v; got %v", SupportedSignatureAlgorithmIDs, algorithms)
}

func validateTrustAnchor(anchor *TrustAnchor) error {
	if anchor.Format != TrustAnchorFormat || anchor.FormatVersion != TrustAnchorFormatVer {
		return fmt.Errorf("unsupported trust anchor format/version")
	}
	if len(anchor.Signers) == 0 {
		return fmt.Errorf("trust anchor contains no signers")
	}
	identities := map[string]bool{}
	keyIDs := map[string]bool{}
	for i := range anchor.Signers {
		signer := &anchor.Signers[i]
		if strings.TrimSpace(signer.Identity) == "" {
			return fmt.Errorf("trust anchor signer %d has empty identity", i+1)
		}
		if identities[signer.Identity] {
			return fmt.Errorf("duplicate trust anchor identity %q", signer.Identity)
		}
		identities[signer.Identity] = true
		for _, value := range []string{signer.PublicKeyP521, signer.PublicKeyP384, signer.PublicKeyMLDSA} {
			if strings.Contains(value, "PRIVATE KEY") {
				return fmt.Errorf("trust anchor must contain public keys only")
			}
		}
		from, err := time.Parse(time.RFC3339, signer.ValidFrom)
		if err != nil {
			return fmt.Errorf("trust anchor %q validFrom is not RFC3339: %w", signer.Identity, err)
		}
		to, err := time.Parse(time.RFC3339, signer.ValidUntil)
		if err != nil {
			return fmt.Errorf("trust anchor %q validUntil is not RFC3339: %w", signer.Identity, err)
		}
		if !from.Before(to) {
			return fmt.Errorf("trust anchor %q validity window is empty", signer.Identity)
		}
		signer.fromTime = from.UTC()
		signer.toTime = to.UTC()
		if len(signer.Roles) == 0 {
			return fmt.Errorf("trust anchor %q has no roles", signer.Identity)
		}
		roleNames := map[string]bool{}
		needP521, needP384, needMLDSA := false, false, false
		for _, role := range signer.Roles {
			if role.Name != PurposeArchive && role.Name != PurposeSBOM {
				return fmt.Errorf("trust anchor %q has unsupported role %q", signer.Identity, role.Name)
			}
			if roleNames[role.Name] {
				return fmt.Errorf("trust anchor %q has duplicate role %q", signer.Identity, role.Name)
			}
			roleNames[role.Name] = true
			if len(role.AcceptedAlgorithms) == 0 {
				return fmt.Errorf("trust anchor %q role %q has no acceptedAlgorithms", signer.Identity, role.Name)
			}
			seenAlg := map[string]bool{}
			for _, algorithm := range role.AcceptedAlgorithms {
				if !isSupportedAlgorithmID(algorithm) {
					return fmt.Errorf("trust anchor %q role %q has unsupported algorithm %q; supported: %s", signer.Identity, role.Name, algorithm, strings.Join(SupportedSignatureAlgorithmIDs, ", "))
				}
				if seenAlg[algorithm] {
					return fmt.Errorf("trust anchor %q role %q has duplicate algorithm %q", signer.Identity, role.Name, algorithm)
				}
				seenAlg[algorithm] = true
			}
			tier, err := tierForAlgorithms(role.AcceptedAlgorithms)
			if err != nil {
				return fmt.Errorf("trust anchor %q role %q: %w", signer.Identity, role.Name, err)
			}
			switch tier {
			case TierBoth:
				needP521, needMLDSA = true, true
			case TierP521:
				needP521 = true
			case TierP384:
				needP384 = true
			case TierP384MLDSA87:
				needP384, needMLDSA = true, true
			}
		}
		if needP521 && (strings.TrimSpace(signer.PublicKeyP521) == "" || strings.TrimSpace(signer.KeyIDP521) == "") {
			return fmt.Errorf("trust anchor %q role requires P-521 key and keyIdP521", signer.Identity)
		}
		if needMLDSA && (strings.TrimSpace(signer.PublicKeyMLDSA) == "" || strings.TrimSpace(signer.KeyIDMLDSA87) == "") {
			return fmt.Errorf("trust anchor %q role requires ML-DSA-87 key and keyIdMLDSA87", signer.Identity)
		}
		if needP384 && (strings.TrimSpace(signer.PublicKeyP384) == "" || strings.TrimSpace(signer.KeyIDP384) == "") {
			return fmt.Errorf("trust anchor %q role requires P-384 key and keyIdP384", signer.Identity)
		}
		if strings.TrimSpace(signer.PublicKeyP521) != "" || strings.TrimSpace(signer.KeyIDP521) != "" {
			p521, err := parseP521PublicKeyPEM(signer.PublicKeyP521)
			if err != nil {
				return fmt.Errorf("trust anchor %q: %w", signer.Identity, err)
			}
			p521ID, err := keyIDForPublicKey(p521)
			if err != nil {
				return err
			}
			if signer.KeyIDP521 != p521ID {
				return fmt.Errorf("trust anchor %q P-521 keyId does not match public key", signer.Identity)
			}
			if keyIDs[p521ID] {
				return fmt.Errorf("duplicate trust anchor keyId %q", p521ID)
			}
			keyIDs[p521ID] = true
			signer.p521Key = p521
		}
		if strings.TrimSpace(signer.PublicKeyP384) != "" || strings.TrimSpace(signer.KeyIDP384) != "" {
			p384, err := parseP384PublicKeyPEM(signer.PublicKeyP384)
			if err != nil {
				return fmt.Errorf("trust anchor %q: %w", signer.Identity, err)
			}
			p384ID, err := keyIDForPublicKey(p384)
			if err != nil {
				return err
			}
			if signer.KeyIDP384 != p384ID {
				return fmt.Errorf("trust anchor %q P-384 keyId does not match public key", signer.Identity)
			}
			if keyIDs[p384ID] {
				return fmt.Errorf("duplicate trust anchor keyId %q", p384ID)
			}
			keyIDs[p384ID] = true
			signer.p384Key = p384
		}
		if strings.TrimSpace(signer.PublicKeyMLDSA) != "" || strings.TrimSpace(signer.KeyIDMLDSA87) != "" {
			mlKey, err := parseMLDSA87PublicKeyPEM(signer.PublicKeyMLDSA)
			if err != nil {
				return fmt.Errorf("trust anchor %q: %w", signer.Identity, err)
			}
			mlID, err := keyIDForPublicKey(mlKey)
			if err != nil {
				return err
			}
			if signer.KeyIDMLDSA87 != mlID {
				return fmt.Errorf("trust anchor %q ML-DSA-87 keyId does not match public key", signer.Identity)
			}
			if keyIDs[mlID] {
				return fmt.Errorf("duplicate trust anchor keyId %q", mlID)
			}
			keyIDs[mlID] = true
			signer.mlKey = mlKey
		}
	}
	return nil
}

func isSupportedAlgorithmID(algorithm string) bool {
	for _, supported := range SupportedSignatureAlgorithmIDs {
		if algorithm == supported {
			return true
		}
	}
	return false
}

type VerifiedSigner struct {
	Identity       string
	KeyIDP521      string
	KeyIDP384      string
	KeyIDMLDSA87   string
	Tier           string
	Algorithms     []string
	StatementTime  time.Time
	CanonicalBytes []byte
}

func VerifyEnvelopeWithAnchor(envelopeBytes, subjectBytes []byte, expectedPath, expectedType string, anchor *TrustAnchor, now time.Time) (*VerifiedSigner, error) {
	return VerifyEnvelopeWithSubject(envelopeBytes, sha256HexBytes(subjectBytes), uint64(len(subjectBytes)), expectedPath, expectedType, anchor, now)
}

func VerifyEnvelopeWithSubject(envelopeBytes []byte, subjectHash string, subjectSize uint64, expectedPath, expectedType string, anchor *TrustAnchor, now time.Time) (*VerifiedSigner, error) {
	return VerifyEnvelopeWithSubjectForTier(envelopeBytes, subjectHash, subjectSize, expectedPath, expectedType, anchor, now, "")
}

// VerifyEnvelopeWithSubjectForTier verifies an envelope and, when expectedTier
// is non-empty, requires the signed statement tier to match the signature
// algorithm recorded in the package metadata. It never downgrades a package to
// a weaker scheme.
func VerifyEnvelopeWithSubjectForTier(envelopeBytes []byte, subjectHash string, subjectSize uint64, expectedPath, expectedType string, anchor *TrustAnchor, now time.Time, expectedTier string) (*VerifiedSigner, error) {
	if anchor == nil {
		return nil, fmt.Errorf("trust anchor is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	envelope, err := ParseEnvelope(envelopeBytes)
	if err != nil {
		return nil, err
	}
	statement := envelope.Statement
	if expectedTier != "" {
		normalized, err := NormalizeSignatureAlgorithm(expectedTier)
		if err != nil {
			return nil, err
		}
		if statement.Tier != normalized {
			return nil, fmt.Errorf("package records signature algorithm %q but signed statement tier is %q; supported: %s", normalized, statement.Tier, supportedSignatureAlgorithmText())
		}
	}
	if expectedPath != "" && statement.Subject.Path != expectedPath {
		return nil, fmt.Errorf("signature subject path %q does not match expected %q", statement.Subject.Path, expectedPath)
	}
	if expectedType != "" && statement.Subject.Type != expectedType {
		return nil, fmt.Errorf("signature subject type %q does not match expected %q", statement.Subject.Type, expectedType)
	}
	if statement.Subject.SHA256 != subjectHash {
		return nil, fmt.Errorf("signature subject sha256 does not match subject")
	}
	if statement.Subject.Size != subjectSize {
		return nil, fmt.Errorf("signature subject size does not match subject")
	}
	created, err := time.Parse(time.RFC3339, statement.Signer.Created)
	if err != nil {
		return nil, err
	}
	created = created.UTC()
	if created.After(now) {
		return nil, fmt.Errorf("signature creation time is in the future")
	}
	var matched *TrustSigner
	for i := range anchor.Signers {
		signer := &anchor.Signers[i]
		if signer.Identity != statement.Signer.Identity {
			continue
		}
		switch statement.Tier {
		case TierBoth:
			if signer.KeyIDP521 == statement.Signer.KeyIDP521 && signer.KeyIDMLDSA87 == statement.Signer.KeyIDMLDSA87 {
				matched = signer
			}
		case TierP521:
			if signer.KeyIDP521 == statement.Signer.KeyIDP521 {
				matched = signer
			}
		case TierP384:
			if signer.KeyIDP384 == statement.Signer.KeyIDP384 {
				matched = signer
			}
		case TierP384MLDSA87:
			if signer.KeyIDP384 == statement.Signer.KeyIDP384 && signer.KeyIDMLDSA87 == statement.Signer.KeyIDMLDSA87 {
				matched = signer
			}
		}
		if matched != nil {
			break
		}
	}
	if matched == nil {
		return nil, fmt.Errorf("signer %q with the statement key IDs is not trusted", statement.Signer.Identity)
	}
	if now.Before(matched.fromTime) || !now.Before(matched.toTime) {
		return nil, fmt.Errorf("trust anchor for %q is not valid at verification time %s (valid %s to %s)", matched.Identity, now.Format(time.RFC3339), matched.ValidFrom, matched.ValidUntil)
	}
	if created.Before(matched.fromTime) || !created.Before(matched.toTime) {
		return nil, fmt.Errorf("signature creation time %s is outside the trust anchor validity window", statement.Signer.Created)
	}
	var role *TrustRole
	for i := range matched.Roles {
		if matched.Roles[i].Name == statement.Purpose {
			role = &matched.Roles[i]
			break
		}
	}
	if role == nil {
		return nil, fmt.Errorf("trust anchor %q does not permit role %q", matched.Identity, statement.Purpose)
	}
	if !sameStringSet(role.AcceptedAlgorithms, statement.RequiredAlgorithms) {
		return nil, fmt.Errorf("trust anchor role %q acceptedAlgorithms %v do not match signed requiredAlgorithms %v", role.Name, role.AcceptedAlgorithms, statement.RequiredAlgorithms)
	}
	canonical, err := statement.canonicalBytes()
	if err != nil {
		return nil, err
	}
	verified := map[string]bool{}
	for _, signature := range envelope.Signatures {
		sigBytes, err := base64.StdEncoding.Strict().DecodeString(signature.Signature)
		if err != nil {
			return nil, fmt.Errorf("decoding %s signature: %w", signature.Algorithm, err)
		}
		switch signature.Algorithm {
		case AlgorithmP521:
			if matched.p521Key == nil {
				return nil, fmt.Errorf("trust anchor %q has no P-521 public key", matched.Identity)
			}
			hash := sha512.Sum512(canonical)
			if !ecdsa.VerifyASN1(matched.p521Key, hash[:], sigBytes) {
				return nil, fmt.Errorf("P-521 signature verification failed")
			}
			verified[AlgorithmP521] = true
		case AlgorithmP384:
			if matched.p384Key == nil {
				return nil, fmt.Errorf("trust anchor %q has no P-384 public key", matched.Identity)
			}
			hash := sha512.Sum384(canonical)
			if !ecdsa.VerifyASN1(matched.p384Key, hash[:], sigBytes) {
				return nil, fmt.Errorf("P-384 signature verification failed")
			}
			verified[AlgorithmP384] = true
		case AlgorithmMLDSA87:
			if matched.mlKey == nil {
				return nil, fmt.Errorf("trust anchor %q has no ML-DSA-87 public key", matched.Identity)
			}
			if err := mldsa.Verify(matched.mlKey, canonical, sigBytes, nil); err != nil {
				return nil, fmt.Errorf("ML-DSA-87 signature verification failed: %w", err)
			}
			verified[AlgorithmMLDSA87] = true
		default:
			return nil, fmt.Errorf("unsupported signature algorithm %q; supported: %s", signature.Algorithm, strings.Join(SupportedSignatureAlgorithmIDs, ", "))
		}
	}
	for _, required := range statement.RequiredAlgorithms {
		if !verified[required] {
			return nil, fmt.Errorf("required signature algorithm %q was not verified", required)
		}
	}
	return &VerifiedSigner{Identity: matched.Identity, KeyIDP521: matched.KeyIDP521, KeyIDP384: matched.KeyIDP384, KeyIDMLDSA87: matched.KeyIDMLDSA87, Tier: statement.Tier, Algorithms: append([]string(nil), statement.RequiredAlgorithms...), StatementTime: created, CanonicalBytes: canonical}, nil
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	ac := append([]string(nil), a...)
	bc := append([]string(nil), b...)
	sort.Strings(ac)
	sort.Strings(bc)
	for i := range ac {
		if ac[i] != bc[i] {
			return false
		}
	}
	return true
}
