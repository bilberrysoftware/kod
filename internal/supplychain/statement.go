/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package supplychain

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	SignatureFormat     = "kod-signature"
	SignatureFormatVer  = "1"
	StatementFormat     = "kod-signature-statement"
	StatementFormatVer  = "1"
	CanonicalisationJCS = "rfc8785"
	PurposeArchive      = "archive"
	PurposeSBOM         = "sbom"
	TierBoth            = "p521+ml-dsa87"
	TierP521            = "p521"
	TierP384            = "p384"
	TierP384MLDSA87     = "p384+ml-dsa87"
	AlgorithmP521       = "ecdsa-p521-sha512"
	AlgorithmP384       = "ecdsa-p384-sha384"
	AlgorithmMLDSA87    = "ml-dsa-87"
	SubjectTypeArchive  = "archive"
	SubjectTypeSBOM     = "sbom"
)

var (
	DefaultSignatureAlgorithm      = TierBoth
	SupportedSignatureAlgorithms   = []string{TierBoth, TierP521, TierP384, TierP384MLDSA87}
	SupportedSignatureAlgorithmIDs = []string{AlgorithmP521, AlgorithmMLDSA87, AlgorithmP384}
)

// NormalizeSignatureAlgorithm validates a signature scheme identifier. An
// empty value selects the default p521+ml-dsa87 scheme. P-256, P-256+ML-DSA,
// RSA and all other schemes are rejected with the allowed list.
func NormalizeSignatureAlgorithm(value string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if trimmed == "" {
		return DefaultSignatureAlgorithm, nil
	}
	switch trimmed {
	case TierBoth, TierP521, TierP384, TierP384MLDSA87:
		return trimmed, nil
	default:
		return "", fmt.Errorf("unsupported signature algorithm %q; supported: %s", value, strings.Join(SupportedSignatureAlgorithms, ", "))
	}
}

func supportedSignatureAlgorithmText() string {
	return strings.Join(SupportedSignatureAlgorithms, ", ")
}

type StatementSubject struct {
	Path   string `json:"path"`
	Type   string `json:"type"`
	SHA256 string `json:"sha256"`
	Size   uint64 `json:"size"`
}

type StatementSigner struct {
	Identity     string `json:"identity"`
	KeyIDP521    string `json:"keyIdP521,omitempty"`
	KeyIDP384    string `json:"keyIdP384,omitempty"`
	KeyIDMLDSA87 string `json:"keyIdMLDSA87,omitempty"`
	Created      string `json:"created"`
}

type Statement struct {
	Format             string           `json:"format"`
	FormatVersion      string           `json:"formatVersion"`
	Canonicalisation   string           `json:"canonicalisation"`
	Purpose            string           `json:"purpose"`
	Subject            StatementSubject `json:"subject"`
	Signer             StatementSigner  `json:"signer"`
	Tier               string           `json:"tier"`
	RequiredAlgorithms []string         `json:"requiredAlgorithms"`
}

type Signature struct {
	Algorithm string `json:"algorithm"`
	KeyID     string `json:"keyId"`
	Signature string `json:"signature"`
}

type Envelope struct {
	Format        string      `json:"format"`
	FormatVersion string      `json:"formatVersion"`
	Statement     Statement   `json:"statement"`
	Signatures    []Signature `json:"signatures"`
}

func signerKeyFieldsForTier(tier string) ([]string, error) {
	switch tier {
	case TierBoth:
		return []string{"identity", "keyIdP521", "keyIdMLDSA87", "created"}, nil
	case TierP521:
		return []string{"identity", "keyIdP521", "created"}, nil
	case TierP384:
		return []string{"identity", "keyIdP384", "created"}, nil
	case TierP384MLDSA87:
		return []string{"identity", "keyIdP384", "keyIdMLDSA87", "created"}, nil
	default:
		return nil, fmt.Errorf("unsupported signature tier %q; supported: %s", tier, supportedSignatureAlgorithmText())
	}
}

func (s Statement) canonicalBytes() ([]byte, error) {
	algorithms := make([]any, 0, len(s.RequiredAlgorithms))
	for _, algorithm := range s.RequiredAlgorithms {
		algorithms = append(algorithms, algorithm)
	}
	signer := map[string]any{
		"identity": s.Signer.Identity,
		"created":  s.Signer.Created,
	}
	switch s.Tier {
	case TierBoth:
		signer["keyIdP521"] = s.Signer.KeyIDP521
		signer["keyIdMLDSA87"] = s.Signer.KeyIDMLDSA87
	case TierP521:
		signer["keyIdP521"] = s.Signer.KeyIDP521
	case TierP384:
		signer["keyIdP384"] = s.Signer.KeyIDP384
	case TierP384MLDSA87:
		signer["keyIdP384"] = s.Signer.KeyIDP384
		signer["keyIdMLDSA87"] = s.Signer.KeyIDMLDSA87
	default:
		return nil, fmt.Errorf("unsupported signature tier %q; supported: %s", s.Tier, supportedSignatureAlgorithmText())
	}
	return Canonicalize(map[string]any{
		"format":           s.Format,
		"formatVersion":    s.FormatVersion,
		"canonicalisation": s.Canonicalisation,
		"purpose":          s.Purpose,
		"subject": map[string]any{
			"path":   s.Subject.Path,
			"type":   s.Subject.Type,
			"sha256": s.Subject.SHA256,
			"size":   s.Subject.Size,
		},
		"signer":             signer,
		"tier":               s.Tier,
		"requiredAlgorithms": algorithms,
	})
}

func requiredAlgorithmsForTier(tier string) ([]string, error) {
	switch tier {
	case TierBoth:
		return []string{AlgorithmP521, AlgorithmMLDSA87}, nil
	case TierP521:
		return []string{AlgorithmP521}, nil
	case TierP384:
		return []string{AlgorithmP384}, nil
	case TierP384MLDSA87:
		return []string{AlgorithmP384, AlgorithmMLDSA87}, nil
	default:
		return nil, fmt.Errorf("unsupported signature tier %q; supported: %s", tier, supportedSignatureAlgorithmText())
	}
}

func exactJSONKeys(object map[string]any, keys ...string) error {
	allowed := map[string]bool{}
	for _, key := range keys {
		allowed[key] = true
	}
	for key := range object {
		if !allowed[key] {
			return fmt.Errorf("unknown JSON field %q", key)
		}
	}
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			return fmt.Errorf("missing JSON field %q", key)
		}
	}
	return nil
}

func jsonString(object map[string]any, key string) (string, error) {
	value, ok := object[key]
	if !ok {
		return "", fmt.Errorf("missing JSON field %q", key)
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("JSON field %q must be a string", key)
	}
	return text, nil
}

func jsonObject(object map[string]any, key string) (map[string]any, error) {
	value, ok := object[key]
	if !ok {
		return nil, fmt.Errorf("missing JSON field %q", key)
	}
	nested, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("JSON field %q must be an object", key)
	}
	return nested, nil
}

func jsonArray(object map[string]any, key string) ([]any, error) {
	value, ok := object[key]
	if !ok {
		return nil, fmt.Errorf("missing JSON field %q", key)
	}
	array, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("JSON field %q must be an array", key)
	}
	return array, nil
}

func jsonUint64(object map[string]any, key string) (uint64, error) {
	value, ok := object[key]
	if !ok {
		return 0, fmt.Errorf("missing JSON field %q", key)
	}
	number, ok := value.(json.Number)
	if !ok {
		return 0, fmt.Errorf("JSON field %q must be an integer", key)
	}
	text := number.String()
	if strings.ContainsAny(text, ".eE+") {
		return 0, fmt.Errorf("JSON field %q must be a non-negative integer", key)
	}
	parsed, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("JSON field %q must be a non-negative integer", key)
	}
	return parsed, nil
}

func parseStatementMap(object map[string]any) (Statement, error) {
	var statement Statement
	if err := exactJSONKeys(object, "format", "formatVersion", "canonicalisation", "purpose", "subject", "signer", "tier", "requiredAlgorithms"); err != nil {
		return statement, err
	}
	var err error
	if statement.Format, err = jsonString(object, "format"); err != nil {
		return statement, err
	}
	if statement.FormatVersion, err = jsonString(object, "formatVersion"); err != nil {
		return statement, err
	}
	if statement.Canonicalisation, err = jsonString(object, "canonicalisation"); err != nil {
		return statement, err
	}
	if statement.Purpose, err = jsonString(object, "purpose"); err != nil {
		return statement, err
	}
	if statement.Tier, err = jsonString(object, "tier"); err != nil {
		return statement, err
	}
	if statement.Format != StatementFormat || statement.FormatVersion != StatementFormatVer {
		return statement, fmt.Errorf("unsupported signature statement format/version")
	}
	if statement.Canonicalisation != CanonicalisationJCS {
		return statement, fmt.Errorf("unsupported statement canonicalisation %q", statement.Canonicalisation)
	}
	if statement.Purpose != PurposeArchive && statement.Purpose != PurposeSBOM {
		return statement, fmt.Errorf("unsupported statement purpose %q", statement.Purpose)
	}
	subjectMap, err := jsonObject(object, "subject")
	if err != nil {
		return statement, err
	}
	if err := exactJSONKeys(subjectMap, "path", "type", "sha256", "size"); err != nil {
		return statement, err
	}
	if statement.Subject.Path, err = jsonString(subjectMap, "path"); err != nil {
		return statement, err
	}
	if statement.Subject.Type, err = jsonString(subjectMap, "type"); err != nil {
		return statement, err
	}
	if statement.Subject.SHA256, err = jsonString(subjectMap, "sha256"); err != nil {
		return statement, err
	}
	if statement.Subject.Size, err = jsonUint64(subjectMap, "size"); err != nil {
		return statement, err
	}
	if err := validateSubjectPath(statement.Subject.Path); err != nil {
		return statement, err
	}
	if statement.Subject.Type != SubjectTypeArchive && statement.Subject.Type != SubjectTypeSBOM {
		return statement, fmt.Errorf("unsupported subject type %q", statement.Subject.Type)
	}
	if statement.Subject.Type != statement.Purpose {
		return statement, fmt.Errorf("subject type %q does not match purpose %q", statement.Subject.Type, statement.Purpose)
	}
	if !isLowerSHA256Hex(statement.Subject.SHA256) {
		return statement, fmt.Errorf("subject sha256 must be 64 lowercase hex characters")
	}
	signerMap, err := jsonObject(object, "signer")
	if err != nil {
		return statement, err
	}
	signerFields, err := signerKeyFieldsForTier(statement.Tier)
	if err != nil {
		return statement, err
	}
	if err := exactJSONKeys(signerMap, signerFields...); err != nil {
		return statement, err
	}
	if statement.Signer.Identity, err = jsonString(signerMap, "identity"); err != nil {
		return statement, err
	}
	if statement.Signer.Created, err = jsonString(signerMap, "created"); err != nil {
		return statement, err
	}
	if strings.TrimSpace(statement.Signer.Identity) == "" {
		return statement, fmt.Errorf("signer identity must not be empty")
	}
	if _, err := time.Parse(time.RFC3339, statement.Signer.Created); err != nil {
		return statement, fmt.Errorf("signer created must be RFC3339 UTC: %w", err)
	}
	switch statement.Tier {
	case TierBoth:
		if statement.Signer.KeyIDP521, err = jsonString(signerMap, "keyIdP521"); err != nil {
			return statement, err
		}
		if statement.Signer.KeyIDMLDSA87, err = jsonString(signerMap, "keyIdMLDSA87"); err != nil {
			return statement, err
		}
		if !isSHA256KeyID(statement.Signer.KeyIDP521) || !isSHA256KeyID(statement.Signer.KeyIDMLDSA87) {
			return statement, fmt.Errorf("signer key IDs must be sha256:<64 lowercase hex>")
		}
	case TierP521:
		if statement.Signer.KeyIDP521, err = jsonString(signerMap, "keyIdP521"); err != nil {
			return statement, err
		}
		if !isSHA256KeyID(statement.Signer.KeyIDP521) {
			return statement, fmt.Errorf("signer key IDs must be sha256:<64 lowercase hex>")
		}
	case TierP384:
		if statement.Signer.KeyIDP384, err = jsonString(signerMap, "keyIdP384"); err != nil {
			return statement, err
		}
		if !isSHA256KeyID(statement.Signer.KeyIDP384) {
			return statement, fmt.Errorf("signer key IDs must be sha256:<64 lowercase hex>")
		}
	case TierP384MLDSA87:
		if statement.Signer.KeyIDP384, err = jsonString(signerMap, "keyIdP384"); err != nil {
			return statement, err
		}
		if statement.Signer.KeyIDMLDSA87, err = jsonString(signerMap, "keyIdMLDSA87"); err != nil {
			return statement, err
		}
		if !isSHA256KeyID(statement.Signer.KeyIDP384) || !isSHA256KeyID(statement.Signer.KeyIDMLDSA87) {
			return statement, fmt.Errorf("signer key IDs must be sha256:<64 lowercase hex>")
		}
	}
	required, err := requiredAlgorithmsForTier(statement.Tier)
	if err != nil {
		return statement, err
	}
	algorithms, err := jsonArray(object, "requiredAlgorithms")
	if err != nil {
		return statement, err
	}
	if len(algorithms) != len(required) {
		return statement, fmt.Errorf("requiredAlgorithms does not match tier %q", statement.Tier)
	}
	for i, raw := range algorithms {
		algorithm, ok := raw.(string)
		if !ok || algorithm != required[i] {
			return statement, fmt.Errorf("requiredAlgorithms does not match tier %q", statement.Tier)
		}
	}
	statement.RequiredAlgorithms = append([]string(nil), required...)
	return statement, nil
}

func ParseEnvelope(data []byte) (*Envelope, error) {
	value, err := DecodeStrictJSON(data)
	if err != nil {
		return nil, err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("signature envelope must be a JSON object")
	}
	if err := exactJSONKeys(object, "format", "formatVersion", "statement", "signatures"); err != nil {
		return nil, err
	}
	format, err := jsonString(object, "format")
	if err != nil {
		return nil, err
	}
	version, err := jsonString(object, "formatVersion")
	if err != nil {
		return nil, err
	}
	if format != SignatureFormat || version != SignatureFormatVer {
		return nil, fmt.Errorf("unsupported signature envelope format/version")
	}
	statementMap, err := jsonObject(object, "statement")
	if err != nil {
		return nil, err
	}
	statement, err := parseStatementMap(statementMap)
	if err != nil {
		return nil, err
	}
	rawSignatures, err := jsonArray(object, "signatures")
	if err != nil {
		return nil, err
	}
	if len(rawSignatures) != len(statement.RequiredAlgorithms) {
		return nil, fmt.Errorf("signature count does not match signed requiredAlgorithms")
	}
	seen := map[string]bool{}
	envelope := &Envelope{Format: format, FormatVersion: version, Statement: statement}
	for _, raw := range rawSignatures {
		signatureMap, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("signature entry must be an object")
		}
		if err := exactJSONKeys(signatureMap, "algorithm", "keyId", "signature"); err != nil {
			return nil, err
		}
		algorithm, err := jsonString(signatureMap, "algorithm")
		if err != nil {
			return nil, err
		}
		keyID, err := jsonString(signatureMap, "keyId")
		if err != nil {
			return nil, err
		}
		signatureText, err := jsonString(signatureMap, "signature")
		if err != nil {
			return nil, err
		}
		if seen[algorithm] {
			return nil, fmt.Errorf("duplicate signature algorithm %q", algorithm)
		}
		seen[algorithm] = true
		allowed := false
		for _, required := range statement.RequiredAlgorithms {
			if algorithm == required {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("signature algorithm %q is not declared in the signed statement", algorithm)
		}
		switch algorithm {
		case AlgorithmP521:
			if keyID != statement.Signer.KeyIDP521 {
				return nil, fmt.Errorf("P-521 signature keyId does not match signed statement")
			}
		case AlgorithmP384:
			if keyID != statement.Signer.KeyIDP384 {
				return nil, fmt.Errorf("P-384 signature keyId does not match signed statement")
			}
		case AlgorithmMLDSA87:
			if keyID != statement.Signer.KeyIDMLDSA87 {
				return nil, fmt.Errorf("ML-DSA-87 signature keyId does not match signed statement")
			}
		}
		if strings.TrimSpace(signatureText) == "" || strings.ContainsAny(signatureText, " \t\r\n") {
			return nil, fmt.Errorf("invalid strict base64 signature for %s", algorithm)
		}
		signatureBytes, err := base64.StdEncoding.Strict().DecodeString(signatureText)
		if err != nil {
			return nil, fmt.Errorf("invalid base64 signature for %s: %w", algorithm, err)
		}
		envelope.Signatures = append(envelope.Signatures, Signature{Algorithm: algorithm, KeyID: keyID, Signature: base64.StdEncoding.EncodeToString(signatureBytes)})
	}
	for _, required := range statement.RequiredAlgorithms {
		if !seen[required] {
			return nil, fmt.Errorf("missing required signature algorithm %q", required)
		}
	}
	return envelope, nil
}

func validateSubjectPath(path string) error {
	if path == "" || strings.HasPrefix(path, "/") || strings.Contains(path, `\`) || strings.ContainsRune(path, '\x00') || strings.Contains(path, "..") {
		return fmt.Errorf("unsafe subject path %q", path)
	}
	return nil
}

func isLowerSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			continue
		}
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func isSHA256KeyID(value string) bool {
	return strings.HasPrefix(value, "sha256:") && isLowerSHA256Hex(strings.TrimPrefix(value, "sha256:"))
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func SignSubject(subjectPath, subjectType string, subjectBytes []byte, keys *SigningKeys, created time.Time) ([]byte, error) {
	return signStatementWithSubject(subjectPath, subjectType, sha256HexBytes(subjectBytes), uint64(len(subjectBytes)), keys, created)
}

func SignFileSubject(subjectPath, subjectType, filePath string, keys *SigningKeys, created time.Time) ([]byte, error) {
	hash, size, err := hashFileStreaming(filePath)
	if err != nil {
		return nil, err
	}
	return signStatementWithSubject(subjectPath, subjectType, hash, uint64(size), keys, created)
}

func signStatementWithSubject(subjectPath, subjectType, subjectHash string, subjectSize uint64, keys *SigningKeys, created time.Time) ([]byte, error) {
	if keys == nil {
		return nil, fmt.Errorf("signing keys are required")
	}
	scheme, err := NormalizeSignatureAlgorithm(keys.Scheme)
	if err != nil {
		return nil, err
	}
	if err := validateSubjectPath(subjectPath); err != nil {
		return nil, err
	}
	required, err := requiredAlgorithmsForTier(scheme)
	if err != nil {
		return nil, err
	}
	statement := Statement{
		Format:             StatementFormat,
		FormatVersion:      StatementFormatVer,
		Canonicalisation:   CanonicalisationJCS,
		Purpose:            subjectType,
		Subject:            StatementSubject{Path: subjectPath, Type: subjectType, SHA256: subjectHash, Size: subjectSize},
		Signer:             StatementSigner{Identity: keys.Identity, Created: created.UTC().Format(time.RFC3339)},
		Tier:               scheme,
		RequiredAlgorithms: required,
	}
	switch scheme {
	case TierBoth:
		if keys.KeyIDP521 == "" || keys.KeyIDMLDSA87 == "" {
			return nil, fmt.Errorf("signing keys do not include P-521 and ML-DSA-87 key IDs required by scheme %q", scheme)
		}
		statement.Signer.KeyIDP521 = keys.KeyIDP521
		statement.Signer.KeyIDMLDSA87 = keys.KeyIDMLDSA87
	case TierP521:
		if keys.KeyIDP521 == "" {
			return nil, fmt.Errorf("signing keys do not include a P-521 key ID required by scheme %q", scheme)
		}
		statement.Signer.KeyIDP521 = keys.KeyIDP521
	case TierP384:
		if keys.KeyIDP384 == "" {
			return nil, fmt.Errorf("signing keys do not include a P-384 key ID required by scheme %q", scheme)
		}
		statement.Signer.KeyIDP384 = keys.KeyIDP384
	case TierP384MLDSA87:
		if keys.KeyIDP384 == "" || keys.KeyIDMLDSA87 == "" {
			return nil, fmt.Errorf("signing keys do not include P-384 and ML-DSA-87 key IDs required by scheme %q", scheme)
		}
		statement.Signer.KeyIDP384 = keys.KeyIDP384
		statement.Signer.KeyIDMLDSA87 = keys.KeyIDMLDSA87
	}
	canonical, err := statement.canonicalBytes()
	if err != nil {
		return nil, err
	}
	signatures, err := signCanonicalWithOpenSSL(scheme, canonical, keys)
	if err != nil {
		return nil, err
	}
	envelope := Envelope{
		Format:        SignatureFormat,
		FormatVersion: SignatureFormatVer,
		Statement:     statement,
		Signatures:    signatures,
	}
	encoded, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(encoded, '\n'), nil
}
