@integration
Feature: External ORAS wrapper integration
  In order to verify wrapper creation with the external ORAS CLI
  As a Kubernetes engineer
  I need an opt-in scenario excluded from hermetic PR CI

  @integration
  Scenario: Pack a package into .kodoci using external ORAS
    Given a deterministic package fixture for ORAS
    When I pack the package using ORAS
    Then the ORAS wrapper inspects as valid
