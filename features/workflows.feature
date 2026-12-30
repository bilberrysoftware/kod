Feature: Packaging, provenance and local workflow scenarios
  In order to validate Kod workflows without external systems
  As a Kubernetes engineer
  I need deterministic scenarios for packaging, OCI wrappers, provenance and platform rules

  Scenario: Process a deterministic chart fixture into hints and containers
    Given the repository chart fixture "postgres"
    When I process the chart fixture into hints
    Then the processed hints file has format metadata
    And the processed chart has at least 1 container

  Scenario: Reject latest tag by default and allow with override
    Given a container image "docker.io" "library/busybox" tag "latest" digest ""
    When I validate the container tag policy without override
    Then validation fails mentioning "latest"
    When I validate the container tag policy with override
    Then validation succeeds

  Scenario: Reject conflicting destination digest before copy
    Given a container digest conflict from "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" to "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
    When I validate the container digest conflict
    Then validation fails mentioning "refusing to overwrite"

  Scenario: Platform naming and deploy target validation
    Given a package archive name "kod-demo-1.0.0.kodpkg" for platform "linux" "arm64"
    When I apply the platform filename suffix
    Then the archive filename is "kod-demo-1.0.0-linux-arm64.kodpkg"
    When I validate deploy target "linux" "amd64" for package "arm64" "kod-demo-1.0.0-linux-arm64.kodpkg"
    Then validation fails mentioning "does not match deploy target"

  Scenario: Inspect and unpack a deterministic .kodoci wrapper
    Given a deterministic .kodoci fixture
    When I inspect the .kodoci fixture
    Then the wrapper package is "demo" version "1.0.0" architecture "amd64"
    And the wrapper layer digest matches
    When I unpack the .kodoci fixture
    Then the restored .kodpkg bytes match the fixture

  Scenario: Reject a tampered .kodoci wrapper
    Given a deterministic .kodoci fixture
    When I tamper with the .kodoci layer
    Then inspecting the .kodoci fails

  Scenario: Populate and deploy split metadata round trip
    Given a .kodapp provenance fixture
    When I archive and extract the .kodapp fixture
    Then the extracted .kodapp has arch "amd64"
    And the local overlay maps "docker.io/example/app:1.0.0" to "registry.example/kod/containers/docker.io/example/app:1.0.0"
    And the extracted provenance validates

  Scenario: Reject bad references, strange characters and malformed wrappers
    Given a registry reference "user:pass@registry.example.com/kod/demo:1.0.0"
    When I validate the OCI push reference
    Then validation fails mentioning "credentials"
    Given a registry reference "registry.example.com/kod/demo"
    When I validate the OCI pull reference
    Then validation fails mentioning "tag or digest"
    Given an invalid target OS "pdp11"
    When I validate the target OS
    Then validation fails mentioning "unsupported target OS"
    Given a malformed .kodoci file
    When I inspect the malformed .kodoci file
    Then inspection fails
