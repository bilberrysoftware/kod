/*
Copyright © 2026-2027 Kod project Contributors
SPDX-License-Identifier: Apache-2.0
*/

package supplychain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	SPDXVersion     = "SPDX-2.3"
	SPDXDataLicense = "CC0-1.0"
	SBOMDir         = "sbom"
)

type SBOMComponent struct {
	Kind       string `json:"-"`
	Name       string
	Version    string
	Supplier   string
	Originator string
	License    string
	PURL       string
	SHA256     string
	Comment    string
}

type SBOMInput struct {
	Name               string
	Version            string
	Platform           string
	PackageType        string
	GenerationContext  string
	Producer           string
	ToolVersion        string
	Created            string
	SignatureAlgorithm string
	Components         []SBOMComponent
	KnownUnknowns      []string
}

type spdxCreationInfo struct {
	Created            string   `json:"created"`
	Creators           []string `json:"creators"`
	LicenseListVersion string   `json:"licenseListVersion,omitempty"`
	Comment            string   `json:"comment,omitempty"`
}

type spdxChecksum struct {
	Algorithm     string `json:"algorithm"`
	ChecksumValue string `json:"checksumValue"`
}

type spdxExternalRef struct {
	ReferenceCategory string `json:"referenceCategory"`
	ReferenceType     string `json:"referenceType"`
	ReferenceLocator  string `json:"referenceLocator"`
}

type spdxPackage struct {
	SPDXID           string            `json:"SPDXID"`
	Name             string            `json:"name"`
	VersionInfo      string            `json:"versionInfo"`
	Supplier         string            `json:"supplier"`
	Originator       string            `json:"originator"`
	DownloadLocation string            `json:"downloadLocation"`
	LicenseConcluded string            `json:"licenseConcluded"`
	LicenseDeclared  string            `json:"licenseDeclared"`
	Checksums        []spdxChecksum    `json:"checksums,omitempty"`
	ExternalRefs     []spdxExternalRef `json:"externalRefs,omitempty"`
	Comment          string            `json:"comment,omitempty"`
}

type spdxFile struct {
	SPDXID             string         `json:"SPDXID"`
	FileName           string         `json:"fileName"`
	Checksums          []spdxChecksum `json:"checksums"`
	LicenseConcluded   string         `json:"licenseConcluded"`
	LicenseInfoInFiles []string       `json:"licenseInfoInFiles"`
}

type spdxRelationship struct {
	SPDXElementID      string `json:"spdxElementId"`
	RelationshipType   string `json:"relationshipType"`
	RelatedSPDXElement string `json:"relatedSpdxElement"`
}

type spdxDocument struct {
	SPDXVersion       string             `json:"spdxVersion"`
	DataLicense       string             `json:"dataLicense"`
	SPDXID            string             `json:"SPDXID"`
	Name              string             `json:"name"`
	DocumentNamespace string             `json:"documentNamespace"`
	CreationInfo      spdxCreationInfo   `json:"creationInfo"`
	Packages          []spdxPackage      `json:"packages"`
	Files             []spdxFile         `json:"files"`
	Relationships     []spdxRelationship `json:"relationships"`
}

func spdxID(prefix, value string) string {
	var b strings.Builder
	b.WriteString("SPDXRef-")
	b.WriteString(prefix)
	b.WriteByte('-')
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	if b.Len() == len("SPDXRef-"+prefix+"-") {
		b.WriteString("unnamed")
	}
	return b.String()
}

func sanitiseNamespacePart(value string) string {
	var b strings.Builder
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

func sbomFileName(name, version string) string {
	return "kod-" + sanitiseNamespacePart(name) + "-" + sanitiseNamespacePart(version) + ".spdx.json"
}

func payloadTreeHash(records []FileRecord) string {
	payload := make([]FileRecord, 0, len(records))
	for _, record := range records {
		path := filepath.ToSlash(record.Path)
		if strings.HasPrefix(path, SBOMDir+"/") || path == SumfileName || strings.HasSuffix(path, ".sig.json") {
			continue
		}
		payload = append(payload, FileRecord{Path: path, SHA256: record.SHA256, Size: record.Size, Type: record.Type})
	}
	sort.Slice(payload, func(i, j int) bool { return payload[i].Path < payload[j].Path })
	encoded, _ := json.Marshal(payload)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func WriteSPDXSBOM(root string, input SBOMInput) (string, []byte, error) {
	if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.Version) == "" {
		return "", nil, fmt.Errorf("SBOM package name and version are required")
	}
	entries, err := collectSumfileEntries(root)
	if err != nil {
		return "", nil, fmt.Errorf("collecting SBOM files: %w", err)
	}
	records := make([]FileRecord, 0, len(entries))
	for _, entry := range entries {
		records = append(records, FileRecord{Path: entry.Path, SHA256: entry.SHA256, Size: entry.Size, Type: entry.Type})
	}
	rootHash := payloadTreeHash(records)
	created := strings.TrimSpace(input.Created)
	if created == "" {
		if epoch := strings.TrimSpace(os.Getenv("SOURCE_DATE_EPOCH")); epoch != "" {
			seconds, err := strconv.ParseInt(epoch, 10, 64)
			if err != nil || seconds < 0 {
				return "", nil, fmt.Errorf("invalid SOURCE_DATE_EPOCH %q: must be a non-negative Unix epoch in seconds", epoch)
			}
			created = time.Unix(seconds, 0).UTC().Format(time.RFC3339)
		} else {
			created = time.Now().UTC().Format(time.RFC3339)
		}
	}
	producer := input.Producer
	if producer == "" {
		producer = "Bilberry Software Ltd"
	}
	toolVersion := input.ToolVersion
	if toolVersion == "" {
		toolVersion = "unknown"
	}
	context := input.GenerationContext
	if context == "" {
		context = "package"
	}
	knownUnknowns := append([]string(nil), input.KnownUnknowns...)
	sort.Strings(knownUnknowns)
	knownText := strings.Join(knownUnknowns, ",")
	if knownText == "" {
		knownText = "none"
	}
	signatureAlgorithm, err := NormalizeSignatureAlgorithm(input.SignatureAlgorithm)
	if err != nil {
		return "", nil, err
	}
	comment := fmt.Sprintf("generationContext=%s; packageType=%s; platform=%s; signatureAlgorithm=%s; coverage=payload-and-components-excluding-sbom-sumfile-signatures; rootChecksum=payload-tree-sha256; knownUnknown=%s", context, input.PackageType, input.Platform, signatureAlgorithm, knownText)
	rootPackage := spdxPackage{
		SPDXID:           spdxID("Package", input.Name),
		Name:             input.Name,
		VersionInfo:      input.Version,
		Supplier:         "Organization: " + producer,
		Originator:       "NOASSERTION",
		DownloadLocation: "NOASSERTION",
		LicenseConcluded: "NOASSERTION",
		LicenseDeclared:  "NOASSERTION",
		Checksums:        []spdxChecksum{{Algorithm: "SHA256", ChecksumValue: rootHash}},
		Comment:          fmt.Sprintf("rootChecksum=payload-tree-sha256; signatureAlgorithm=%s; excludes=sbom,kod-sumfile.json,signatures", signatureAlgorithm),
	}
	packages := []spdxPackage{rootPackage}
	relationships := []spdxRelationship{{SPDXElementID: "SPDXRef-DOCUMENT", RelationshipType: "DESCRIBES", RelatedSPDXElement: rootPackage.SPDXID}}
	components := append([]SBOMComponent(nil), input.Components...)
	sort.SliceStable(components, func(i, j int) bool {
		if components[i].Kind != components[j].Kind {
			return components[i].Kind < components[j].Kind
		}
		if components[i].Name != components[j].Name {
			return components[i].Name < components[j].Name
		}
		return components[i].Version < components[j].Version
	})
	seenIDs := map[string]bool{rootPackage.SPDXID: true}
	for _, component := range components {
		kind := component.Kind
		if kind == "" {
			kind = "component"
		}
		version := component.Version
		if strings.TrimSpace(version) == "" {
			version = "NOASSERTION"
		}
		supplier := component.Supplier
		if strings.TrimSpace(supplier) == "" {
			supplier = "NOASSERTION"
		}
		originator := component.Originator
		if strings.TrimSpace(originator) == "" {
			originator = "NOASSERTION"
		}
		licence := component.License
		if strings.TrimSpace(licence) == "" {
			licence = "NOASSERTION"
		}
		checksum := component.SHA256
		var checksums []spdxChecksum
		if checksum != "" {
			checksums = []spdxChecksum{{Algorithm: "SHA256", ChecksumValue: checksum}}
		}
		var refs []spdxExternalRef
		if strings.TrimSpace(component.PURL) != "" {
			refs = []spdxExternalRef{{ReferenceCategory: "PACKAGE-MANAGER", ReferenceType: "purl", ReferenceLocator: component.PURL}}
		}
		id := spdxID("Component", kind+"-"+component.Name+"-"+version)
		for suffix := 2; seenIDs[id]; suffix++ {
			id = spdxID("Component", fmt.Sprintf("%s-%s-%s-%d", kind, component.Name, version, suffix))
		}
		seenIDs[id] = true
		comment := component.Comment
		if strings.TrimSpace(comment) == "" {
			comment = "knownUnknown=supplier,licence"
		}
		packages = append(packages, spdxPackage{
			SPDXID:           id,
			Name:             component.Name,
			VersionInfo:      version,
			Supplier:         supplier,
			Originator:       originator,
			DownloadLocation: "NOASSERTION",
			LicenseConcluded: licence,
			LicenseDeclared:  licence,
			Checksums:        checksums,
			ExternalRefs:     refs,
			Comment:          comment,
		})
		relationshipType := "CONTAINS"
		if kind == "container" {
			relationshipType = "DEPENDS_ON"
		}
		relationships = append(relationships, spdxRelationship{SPDXElementID: rootPackage.SPDXID, RelationshipType: relationshipType, RelatedSPDXElement: id})
	}
	files := make([]spdxFile, 0, len(entries))
	for _, entry := range entries {
		path := filepath.ToSlash(entry.Path)
		if strings.HasPrefix(path, SBOMDir+"/") || path == SumfileName || strings.HasSuffix(path, ".sig.json") {
			continue
		}
		fileID := spdxID("File", path)
		files = append(files, spdxFile{
			SPDXID:             fileID,
			FileName:           path,
			Checksums:          []spdxChecksum{{Algorithm: "SHA256", ChecksumValue: entry.SHA256}},
			LicenseConcluded:   "NOASSERTION",
			LicenseInfoInFiles: []string{"NOASSERTION"},
		})
		relationships = append(relationships, spdxRelationship{SPDXElementID: rootPackage.SPDXID, RelationshipType: "CONTAINS", RelatedSPDXElement: fileID})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].FileName < files[j].FileName })
	sort.Slice(relationships, func(i, j int) bool {
		if relationships[i].SPDXElementID != relationships[j].SPDXElementID {
			return relationships[i].SPDXElementID < relationships[j].SPDXElementID
		}
		if relationships[i].RelationshipType != relationships[j].RelationshipType {
			return relationships[i].RelationshipType < relationships[j].RelationshipType
		}
		return relationships[i].RelatedSPDXElement < relationships[j].RelatedSPDXElement
	})
	document := spdxDocument{
		SPDXVersion:       SPDXVersion,
		DataLicense:       SPDXDataLicense,
		SPDXID:            "SPDXRef-DOCUMENT",
		Name:              "kod-" + input.Name + "-" + input.Version,
		DocumentNamespace: fmt.Sprintf("https://bilberrysoftware.com/spdx/kod/%s/%s/%s", sanitiseNamespacePart(input.Name), sanitiseNamespacePart(input.Version), sanitiseNamespacePart(input.Platform)),
		CreationInfo: spdxCreationInfo{
			Created:  created,
			Creators: []string{"Organization: " + producer, "Tool: kod-" + toolVersion},
			Comment:  comment,
		},
		Packages:      packages,
		Files:         files,
		Relationships: relationships,
	}
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return "", nil, err
	}
	data = append(data, '\n')
	relPath := SBOMDir + "/" + sbomFileName(input.Name, input.Version)
	fullPath := filepath.Join(root, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return "", nil, err
	}
	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return "", nil, err
	}
	return relPath, data, nil
}

func spdxSignatureAlgorithmFromComment(comment string) (string, error) {
	var found string
	for _, part := range strings.Split(comment, ";") {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "signatureAlgorithm=") {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("SPDX comment contains duplicate signatureAlgorithm entries")
		}
		found = strings.TrimSpace(strings.TrimPrefix(part, "signatureAlgorithm="))
	}
	if found == "" {
		return "", fmt.Errorf("SPDX document missing recorded signatureAlgorithm")
	}
	return NormalizeSignatureAlgorithm(found)
}

func validateSPDXPackageFields(pkg spdxPackage, label string) error {
	if !strings.HasPrefix(pkg.SPDXID, "SPDXRef-") || strings.TrimSpace(pkg.Name) == "" || strings.TrimSpace(pkg.VersionInfo) == "" {
		return fmt.Errorf("%s package %q is missing SPDXID, name or versionInfo", label, pkg.SPDXID)
	}
	if strings.TrimSpace(pkg.DownloadLocation) == "" || strings.TrimSpace(pkg.LicenseConcluded) == "" || strings.TrimSpace(pkg.LicenseDeclared) == "" {
		return fmt.Errorf("%s package %q is missing downloadLocation, licenseConcluded or licenseDeclared", label, pkg.SPDXID)
	}
	for _, checksum := range pkg.Checksums {
		if checksum.Algorithm != "SHA256" || !isLowerSHA256Hex(checksum.ChecksumValue) {
			return fmt.Errorf("%s package %q has invalid SHA256 checksum", label, pkg.SPDXID)
		}
	}
	for _, ref := range pkg.ExternalRefs {
		if strings.TrimSpace(ref.ReferenceCategory) == "" || strings.TrimSpace(ref.ReferenceType) == "" || strings.TrimSpace(ref.ReferenceLocator) == "" {
			return fmt.Errorf("%s package %q has incomplete externalRefs entry", label, pkg.SPDXID)
		}
	}
	return nil
}

// ValidateSPDXSBOM validates the generated SPDX 2.3 JSON document shape.
func ValidateSPDXSBOM(data []byte) error {
	return ValidateSPDXSBOMForAlgorithm(data, "")
}

// ValidateSPDXSBOMForAlgorithm validates the SBOM and requires its recorded
// signatureAlgorithm to match expectedAlgorithm when non-empty.
func ValidateSPDXSBOMForAlgorithm(data []byte, expectedAlgorithm string) error {
	value, err := DecodeStrictJSON(data)
	if err != nil {
		return fmt.Errorf("invalid SPDX JSON: %w", err)
	}
	if _, ok := value.(map[string]any); !ok {
		return fmt.Errorf("SPDX document must be a JSON object")
	}
	var doc spdxDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("invalid SPDX JSON: %w", err)
	}
	if doc.SPDXVersion != SPDXVersion || doc.DataLicense != SPDXDataLicense || doc.SPDXID != "SPDXRef-DOCUMENT" {
		return fmt.Errorf("invalid SPDX document header")
	}
	if strings.TrimSpace(doc.Name) == "" || strings.TrimSpace(doc.DocumentNamespace) == "" {
		return fmt.Errorf("SPDX document missing name or namespace")
	}
	if strings.TrimSpace(doc.CreationInfo.Created) == "" || len(doc.CreationInfo.Creators) == 0 {
		return fmt.Errorf("SPDX document missing creationInfo")
	}
	if _, err := time.Parse(time.RFC3339, doc.CreationInfo.Created); err != nil {
		return fmt.Errorf("SPDX creationInfo.created is not RFC3339: %w", err)
	}
	for _, creator := range doc.CreationInfo.Creators {
		if strings.TrimSpace(creator) == "" {
			return fmt.Errorf("SPDX creationInfo contains an empty creator")
		}
	}
	recordedAlgorithm, err := spdxSignatureAlgorithmFromComment(doc.CreationInfo.Comment)
	if err != nil {
		return err
	}
	if expectedAlgorithm != "" {
		normalizedExpected, err := NormalizeSignatureAlgorithm(expectedAlgorithm)
		if err != nil {
			return err
		}
		if recordedAlgorithm != normalizedExpected {
			return fmt.Errorf("SPDX document records signatureAlgorithm %q but package/signature statement requires %q; supported: %s", recordedAlgorithm, normalizedExpected, supportedSignatureAlgorithmText())
		}
	}
	if len(doc.Packages) == 0 {
		return fmt.Errorf("SPDX document contains no packages")
	}
	rootPackage := doc.Packages[0]
	if err := validateSPDXPackageFields(rootPackage, "root"); err != nil {
		return err
	}
	if len(rootPackage.Checksums) == 0 {
		return fmt.Errorf("SPDX root package is missing its payload-tree SHA256 checksum")
	}
	if !strings.Contains(rootPackage.Comment, "rootChecksum=payload-tree-sha256") {
		return fmt.Errorf("SPDX root package comment is missing rootChecksum=payload-tree-sha256")
	}
	rootAlgorithm, err := spdxSignatureAlgorithmFromComment(rootPackage.Comment)
	if err != nil {
		return fmt.Errorf("SPDX root package: %w", err)
	}
	if rootAlgorithm != recordedAlgorithm {
		return fmt.Errorf("SPDX root package records signatureAlgorithm %q but creationInfo records %q", rootAlgorithm, recordedAlgorithm)
	}
	packageIDs := map[string]bool{}
	for idx, pkg := range doc.Packages {
		if packageIDs[pkg.SPDXID] {
			return fmt.Errorf("SPDX document has duplicate package SPDXID %q", pkg.SPDXID)
		}
		packageIDs[pkg.SPDXID] = true
		if idx > 0 {
			if err := validateSPDXPackageFields(pkg, "component"); err != nil {
				return err
			}
		}
	}
	if len(doc.Files) == 0 {
		return fmt.Errorf("SPDX document contains no payload files")
	}
	fileIDs := map[string]bool{}
	fileNames := map[string]bool{}
	for _, file := range doc.Files {
		if !strings.HasPrefix(file.SPDXID, "SPDXRef-") || strings.TrimSpace(file.FileName) == "" {
			return fmt.Errorf("SPDX file %q is missing SPDXID or fileName", file.SPDXID)
		}
		if err := validateSubjectPath(file.FileName); err != nil {
			return fmt.Errorf("SPDX file %q: %w", file.FileName, err)
		}
		if file.FileName == SumfileName || strings.HasPrefix(file.FileName, SBOMDir+"/") || strings.HasSuffix(file.FileName, ".sig.json") {
			return fmt.Errorf("SPDX file list includes excluded metadata %q", file.FileName)
		}
		if fileIDs[file.SPDXID] {
			return fmt.Errorf("SPDX document has duplicate file SPDXID %q", file.SPDXID)
		}
		fileIDs[file.SPDXID] = true
		if fileNames[file.FileName] {
			return fmt.Errorf("SPDX document has duplicate file name %q", file.FileName)
		}
		fileNames[file.FileName] = true
		if len(file.Checksums) == 0 {
			return fmt.Errorf("SPDX file %q is missing checksums", file.FileName)
		}
		for _, checksum := range file.Checksums {
			if checksum.Algorithm != "SHA256" || !isLowerSHA256Hex(checksum.ChecksumValue) {
				return fmt.Errorf("SPDX file %q has invalid SHA256 checksum", file.FileName)
			}
		}
		if strings.TrimSpace(file.LicenseConcluded) == "" || len(file.LicenseInfoInFiles) == 0 {
			return fmt.Errorf("SPDX file %q is missing license fields", file.FileName)
		}
	}
	if len(doc.Relationships) == 0 {
		return fmt.Errorf("SPDX document contains no relationships")
	}
	describedRoot := false
	for _, relationship := range doc.Relationships {
		if strings.TrimSpace(relationship.SPDXElementID) == "" || strings.TrimSpace(relationship.RelationshipType) == "" || strings.TrimSpace(relationship.RelatedSPDXElement) == "" {
			return fmt.Errorf("SPDX relationship is incomplete")
		}
		if relationship.SPDXElementID == "SPDXRef-DOCUMENT" && relationship.RelationshipType == "DESCRIBES" && relationship.RelatedSPDXElement == rootPackage.SPDXID {
			describedRoot = true
		}
	}
	if !describedRoot {
		return fmt.Errorf("SPDX document does not DESCRIBE its root package")
	}
	return nil
}
