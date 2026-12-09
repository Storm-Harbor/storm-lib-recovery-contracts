package recovery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
)

// NormalizationVersion identifies the exact, immutable canonical byte contract.
const NormalizationVersion = "recovery.stormharbor.io/configuration-normalization/v1alpha1"

// ConfigurationDigest is correlation metadata, not anonymization, an execution
// plan, authentication or approval. Keep the version/kind/algorithm alongside
// Digest when storing or comparing it. Canonical material is not returned.
type ConfigurationDigest struct {
	NormalizationVersion    string `json:"normalizationVersion"`
	ConfigurationAPIVersion string `json:"configurationApiVersion"`
	Kind                    string `json:"kind"`
	Algorithm               string `json:"algorithm"`
	Digest                  string `json:"digest"`
}

// DigestConfiguration validates expected scope and intent before hashing an
// explicitly versioned semantic projection. For untrusted YAML, call DecodeYAML
// first; this function cannot detect fields discarded by a permissive parser.
// Expected scope remains a caller duty, not an authenticated identity proof.
// It performs no I/O, resolves no aliases/secrets and does not mutate c.
func DigestConfiguration(c Configuration, expected Scope) (ConfigurationDigest, error) {
	if err := c.Validate(expected); err != nil {
		return ConfigurationDigest{}, err
	}
	material, err := canonicalConfiguration(c)
	if err != nil {
		// The closed projection contains only supported JSON primitives. Retain
		// a safe failure if a future incompatible implementation violates it.
		return ConfigurationDigest{}, violation(InvalidConfiguration, "configuration")
	}
	sum := sha256.Sum256(material)
	return ConfigurationDigest{
		NormalizationVersion: NormalizationVersion, ConfigurationAPIVersion: APIVersion,
		Kind: ConfigurationKind, Algorithm: "sha256", Digest: hex.EncodeToString(sum[:]),
	}, nil
}

// These private DTOs freeze field presence/order independently of future public
// model additions, JSON tags and encoder interfaces. See the versioned spec.
type normalizedScope struct {
	OrganizationID string `json:"organizationId"`
	ProjectID      string `json:"projectId"`
}

type normalizedMetadata struct {
	Name  string          `json:"name"`
	Scope normalizedScope `json:"scope"`
}

type normalizedReference struct {
	Name  string          `json:"name"`
	Scope normalizedScope `json:"scope"`
}

type normalizedTarget struct {
	Name         string `json:"name"`
	ProviderRef  string `json:"providerRef"`
	Provisioning string `json:"provisioning"`
	PlacementRef string `json:"placementRef"`
	Lifecycle    string `json:"lifecycle"`
	Cleanup      string `json:"cleanup"`
	TTLSeconds   uint32 `json:"ttlSeconds"`
}

type normalizedSecret struct {
	Name    string          `json:"name"`
	Scope   normalizedScope `json:"scope"`
	Purpose string          `json:"purpose"`
}

type normalizedSpec struct {
	Purpose string              `json:"purpose"`
	Source  normalizedReference `json:"source"`
	Target  normalizedTarget    `json:"target"`
	Secrets []normalizedSecret  `json:"secrets"`
}

type normalizedConfiguration struct {
	APIVersion string             `json:"apiVersion"`
	Kind       string             `json:"kind"`
	Metadata   normalizedMetadata `json:"metadata"`
	Spec       normalizedSpec     `json:"spec"`
}

func normalizedScopeOf(scope Scope) normalizedScope {
	return normalizedScope{OrganizationID: scope.OrganizationID, ProjectID: scope.ProjectID}
}

func canonicalConfiguration(c Configuration) ([]byte, error) {
	secrets := make([]normalizedSecret, len(c.Spec.Secrets))
	for i, ref := range c.Spec.Secrets {
		secrets[i] = normalizedSecret{Name: ref.Name, Scope: normalizedScopeOf(ref.Scope), Purpose: ref.Purpose}
	}
	slices.SortFunc(secrets, func(a, b normalizedSecret) int { return strings.Compare(a.Name, b.Name) })
	return json.Marshal(struct {
		Version       string                  `json:"normalizationVersion"`
		Configuration normalizedConfiguration `json:"configuration"`
	}{
		Version: NormalizationVersion,
		Configuration: normalizedConfiguration{
			APIVersion: c.APIVersion, Kind: c.Kind,
			Metadata: normalizedMetadata{Name: c.Metadata.Name, Scope: normalizedScopeOf(c.Metadata.Scope)},
			Spec: normalizedSpec{
				Purpose: string(c.Spec.Purpose),
				Source:  normalizedReference{Name: c.Spec.Source.Name, Scope: normalizedScopeOf(c.Spec.Source.Scope)},
				Target: normalizedTarget{
					Name: c.Spec.Target.Name, ProviderRef: c.Spec.Target.ProviderRef,
					Provisioning: string(c.Spec.Target.Provisioning), PlacementRef: c.Spec.Target.PlacementRef,
					Lifecycle: string(c.Spec.Target.Lifecycle), Cleanup: string(c.Spec.Target.Cleanup), TTLSeconds: c.Spec.Target.TTLSeconds,
				},
				Secrets: secrets,
			},
		},
	})
}
