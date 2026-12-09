package recovery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
)

func digestOf(t *testing.T, c Configuration, scope Scope) ConfigurationDigest {
	t.Helper()
	result, err := DigestConfiguration(c, scope)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestNormalizationGoldenVectors(t *testing.T) {
	// These hashes were independently computed from the hand-authored JSON
	// vectors using Python hashlib, not the production projection/encoder.
	for name, want := range map[string]string{
		"exercise": "b31a7b574821e3f430256febb3cc0a01b5e3ab103f0f755c0319d9aee1bf75e1",
		"restore":  "74cc2a0fa027cda554eb300516148331b1f1334f16250df53dba0c5038fcf8de",
	} {
		t.Run(name, func(t *testing.T) {
			golden, err := os.ReadFile("testdata/normalization/v1alpha1/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			golden = bytes.TrimSuffix(golden, []byte("\n"))
			c := configuration(t, name)
			material, err := canonicalConfiguration(c)
			if err != nil || !bytes.Equal(material, golden) {
				t.Fatalf("canonical contract changed: err=%v\nwant=%s\ngot=%s", err, golden, material)
			}
			digest := digestOf(t, c, exampleScope)
			if digest != (ConfigurationDigest{
				NormalizationVersion:    "recovery.stormharbor.io/configuration-normalization/v1alpha1",
				ConfigurationAPIVersion: "recovery.stormharbor.io/v1alpha1",
				Kind:                    "RecoveryConfiguration", Algorithm: "sha256", Digest: want,
			}) {
				t.Fatalf("golden digest metadata changed: %#v", digest)
			}
			if _, err := hex.DecodeString(digest.Digest); err != nil || len(digest.Digest) != 64 || strings.ToLower(digest.Digest) != digest.Digest {
				t.Fatal("digest must remain lowercase SHA-256 hexadecimal")
			}
		})
	}
}

func TestNormalizationIgnoresAcceptedYAMLPresentation(t *testing.T) {
	base := fixture(t, "exercise")
	want := digestOf(t, configuration(t, "exercise"), exampleScope)
	for name, document := range map[string][]byte{
		"comments": append([]byte("# presentation only\n"), base...),
		"crlf":     bytes.ReplaceAll(base, []byte("\n"), []byte("\r\n")),
		"quoted":   bytes.ReplaceAll(base, []byte("name: service-exercise"), []byte("name: 'service-exercise'")),
		"mapping-order": bytes.Replace(base,
			[]byte("apiVersion: recovery.stormharbor.io/v1alpha1\nkind: RecoveryConfiguration"),
			[]byte("kind: RecoveryConfiguration\napiVersion: recovery.stormharbor.io/v1alpha1"), 1),
	} {
		t.Run(name, func(t *testing.T) {
			if bytes.Equal(document, base) || sha256.Sum256(document) == sha256.Sum256(base) {
				t.Fatal("fixture must have different raw bytes")
			}
			before := slices.Clone(document)
			c, err := DecodeYAML(document, exampleScope)
			if err != nil {
				t.Fatal(err)
			}
			if got := digestOf(t, c, exampleScope); got != want {
				t.Fatal("presentation changed the semantic digest")
			}
			if !bytes.Equal(document, before) {
				t.Fatal("input bytes mutated")
			}
		})
	}
}

func TestNormalizationDefaultsAndSecretSet(t *testing.T) {
	restore := configuration(t, "restore")
	want := digestOf(t, restore, exampleScope)
	restore.Spec.Secrets = []SecretReference{}
	if digestOf(t, restore, exampleScope) != want {
		t.Fatal("nil and empty references must be equivalent")
	}
	explicitZero := append(fixture(t, "restore"), []byte("    ttlSeconds: 0\n")...)
	c, err := DecodeYAML(explicitZero, exampleScope)
	if err != nil || digestOf(t, c, exampleScope) != want {
		t.Fatal("omitted and explicit restore zero expiry must be equivalent", err)
	}
	c = configuration(t, "exercise")
	c.Spec.Secrets = []SecretReference{
		{Name: "z-database", Scope: exampleScope, Purpose: "restore-database"},
		{Name: "a-backups", Scope: exampleScope, Purpose: "read-backup"},
		{Name: "m-key", Scope: exampleScope, Purpose: "decrypt-backup"},
	}
	before := slices.Clone(c.Spec.Secrets)
	want = digestOf(t, c, exampleScope)
	if !slices.Equal(c.Spec.Secrets, before) {
		t.Fatal("normalization reordered caller-owned references")
	}
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		c.Spec.Secrets = []SecretReference{before[order[0]], before[order[1]], before[order[2]]}
		if got := digestOf(t, c, exampleScope); got != want {
			t.Fatal("secret-reference order affected digest", order)
		}
	}
}

func TestDigestBindsAcceptedSemanticChanges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Configuration)
	}{
		{"configuration-name", func(c *Configuration) { c.Metadata.Name = "other-name" }},
		{"source-alias", func(c *Configuration) { c.Spec.Source.Name = "other-source" }},
		{"target-alias", func(c *Configuration) { c.Spec.Target.Name = "other-target" }},
		{"provider-alias", func(c *Configuration) { c.Spec.Target.ProviderRef = "aws-recovery" }},
		{"provisioning", func(c *Configuration) { c.Spec.Target.Provisioning = ExistingTarget }},
		{"placement-alias", func(c *Configuration) { c.Spec.Target.PlacementRef = "other-region" }},
		{"expiry", func(c *Configuration) { c.Spec.Target.TTLSeconds++ }},
		{"maximum-expiry", func(c *Configuration) { c.Spec.Target.TTLSeconds = ^uint32(0) }},
		{"secret-alias", func(c *Configuration) { c.Spec.Secrets[0].Name = "other-secret" }},
		{"secret-purpose", func(c *Configuration) { c.Spec.Secrets[0].Purpose = "read-backup" }},
		{"remove-secret", func(c *Configuration) { c.Spec.Secrets = nil }},
		{"add-secret", func(c *Configuration) {
			c.Spec.Secrets = append(c.Spec.Secrets, SecretReference{Name: "backup", Scope: exampleScope, Purpose: "read-backup"})
		}},
		{"purpose-and-required-lifecycle", func(c *Configuration) {
			c.Spec.Purpose = Restore
			c.Spec.Target.Lifecycle, c.Spec.Target.Cleanup, c.Spec.Target.TTLSeconds = Retained, Retain, 0
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := configuration(t, "exercise")
			before := digestOf(t, c, exampleScope)
			tc.mutate(&c)
			if got := digestOf(t, c, exampleScope); got == before {
				t.Fatal("accepted semantic change was not bound")
			}
		})
	}
	for _, scope := range []Scope{
		{OrganizationID: "Org-example", ProjectID: exampleScope.ProjectID},
		{OrganizationID: exampleScope.OrganizationID, ProjectID: "Project-example"},
	} {
		c := configuration(t, "exercise")
		before := digestOf(t, c, exampleScope)
		c.Metadata.Scope, c.Spec.Source.Scope, c.Spec.Secrets[0].Scope = scope, scope, scope
		if digestOf(t, c, scope) == before {
			t.Fatal("scope spelling/case must remain significant")
		}
	}
}

func TestDigestRejectsInvalidInputWithoutPartialResult(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		code        ErrorCode
		mutate      func(*Configuration, *Scope)
	}{
		{"unsupported-version", "apiVersion", InvalidConfiguration, func(c *Configuration, _ *Scope) { c.APIVersion = "synthetic-canary/v9" }},
		{"unsupported-kind", "kind", InvalidConfiguration, func(c *Configuration, _ *Scope) { c.Kind = "synthetic-canary" }},
		{"invalid-scope", "trustedScope.organizationId", InvalidScope, func(_ *Configuration, s *Scope) { s.OrganizationID = "" }},
		{"foreign-scope", "metadata.scope", ScopeMismatch, func(_ *Configuration, s *Scope) { s.ProjectID = "synthetic-canary" }},
		{"foreign-source", "spec.source.scope", ScopeMismatch, func(c *Configuration, _ *Scope) { c.Spec.Source.Scope.ProjectID = "synthetic-canary" }},
		{"foreign-secret", "spec.secrets.scope", ScopeMismatch, func(c *Configuration, _ *Scope) { c.Spec.Secrets[0].Scope.ProjectID = "synthetic-canary" }},
		{"unsafe-lifecycle", "spec.target.cleanup", InvalidConfiguration, func(c *Configuration, _ *Scope) { c.Spec.Target.Cleanup = Retain }},
		{"duplicate-reference", "spec.secrets.name", DuplicateSecretReference, func(c *Configuration, _ *Scope) { c.Spec.Secrets = append(c.Spec.Secrets, c.Spec.Secrets[0]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, scope := configuration(t, "exercise"), exampleScope
			tc.mutate(&c, &scope)
			got, err := DigestConfiguration(c, scope)
			assertViolation(t, err, tc.code, tc.field)
			if got != (ConfigurationDigest{}) {
				t.Fatal("invalid intent produced a partial digest")
			}
			safe, marshalErr := json.Marshal(err)
			if marshalErr != nil || bytes.Contains(bytes.ToLower(safe), []byte("synthetic-canary")) {
				t.Fatal("diagnostic exposed an input value")
			}
		})
	}
}

func TestDigestResultDoesNotReturnDeclaredValues(t *testing.T) {
	c := configuration(t, "exercise")
	got := digestOf(t, c, exampleScope)
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{c.Metadata.Name, exampleScope.OrganizationID, exampleScope.ProjectID,
		c.Spec.Source.Name, c.Spec.Target.Name, c.Spec.Target.ProviderRef, c.Spec.Target.PlacementRef,
		c.Spec.Secrets[0].Name, c.Spec.Secrets[0].Purpose} {
		if bytes.Contains(encoded, []byte(value)) {
			t.Fatalf("result returned declared value %q", value)
		}
	}
}

func TestConcurrentDigestsKeepScopesAndCallerOrder(t *testing.T) {
	first := configuration(t, "exercise")
	first.Spec.Secrets = append(first.Spec.Secrets, SecretReference{Name: "a-backup", Scope: exampleScope, Purpose: "read-backup"})
	second := first
	second.Spec.Secrets = slices.Clone(first.Spec.Secrets)
	other := Scope{OrganizationID: "other-org", ProjectID: "other-project"}
	second.Metadata.Scope, second.Spec.Source.Scope = other, other
	for i := range second.Spec.Secrets {
		second.Spec.Secrets[i].Scope = other
	}
	want := []ConfigurationDigest{digestOf(t, first, exampleScope), digestOf(t, second, other)}
	if want[0] == want[1] {
		t.Fatal("separate scopes collided")
	}
	beforeFirst, beforeSecond := slices.Clone(first.Spec.Secrets), slices.Clone(second.Spec.Secrets)
	var workers sync.WaitGroup
	errors := make(chan error, 24)
	for i := range 24 {
		workers.Go(func() {
			index := i % 2
			c, scope := first, exampleScope
			if index == 1 {
				c, scope = second, other
			}
			got, err := DigestConfiguration(c, scope)
			if err != nil || got != want[index] {
				errors <- fmt.Errorf("non-deterministic scoped result: %v", err)
			}
		})
	}
	workers.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
	if !slices.Equal(first.Spec.Secrets, beforeFirst) || !slices.Equal(second.Spec.Secrets, beforeSecond) {
		t.Fatal("concurrent digest mutated caller-owned data")
	}
}
