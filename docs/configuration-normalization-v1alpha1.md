# Configuration normalization v1alpha1

This document specifies the candidate shared producer for Stage02, tracked in
[delivery #6](https://github.com/Storm-Harbor/storm-lib-recovery-contracts/issues/6).
It is additive to the existing `RecoveryConfiguration` API and does not change
the released `v0.1.0-alpha.1` module or its schema. Consumers must wait for a
reviewed immutable producer release; no CLI currently exposes this contract.

## Input and result

`DigestConfiguration(Configuration, Scope)` first calls the existing
configuration validator with the caller's independently established expected
scope. Invalid input returns the existing safe typed violation and a zero
`ConfigurationDigest`. At an untrusted YAML boundary, use `DecodeYAML` first:
digesting a Go value cannot recover unknown fields discarded by another parser.
Local expected scope still does not authenticate membership or authorize an
operation.

The result has only `normalizationVersion`, `configurationApiVersion`, `kind`,
`algorithm` and `digest`. Version identifiers, algorithm and digest must travel
together when a later consumer stores/compares the result. The fixed identifiers
are:

- normalization: `recovery.stormharbor.io/configuration-normalization/v1alpha1`;
- configuration: `recovery.stormharbor.io/v1alpha1`;
- kind: `RecoveryConfiguration`;
- algorithm: `sha256`;
- digest: 64 lowercase hexadecimal characters, without a prefix.

## Canonical byte contract

The hashed material is one compact UTF-8 JSON object, **without a BOM or final
newline**. It is an explicitly mapped closed representation, not a generic
serialization of the public Go model and not RFC8785 JSON Canonicalization.
Properties appear in precisely this order:

```text
normalizationVersion
configuration:
  apiVersion
  kind
  metadata:
    name
    scope: organizationId, projectId
  spec:
    purpose
    source: name, scope(organizationId, projectId)
    target:
      name, providerRef, provisioning, placementRef, lifecycle, cleanup, ttlSeconds
    secrets:
      each entry: name, scope(organizationId, projectId), purpose
```

Every listed property is present, including `ttlSeconds:0` for a restore and
`secrets:[]` when no secret references are declared. Values retain their exact
validated spelling and case. There is no trimming, case folding, Unicode
normalization, alias resolution, generated identifier or implicit placement.
All accepted string values in this API are ASCII under existing validation;
JSON string/unsigned-decimal integer encoding follows those primitive values.

Secret references form a set keyed by their unique name in this version. Sort a
private copy by ascending bytewise name; scope and purpose remain part of each
entry. Duplicate names are rejected before sorting, even if the remaining
fields match. The caller's slice, configuration and source bytes are unchanged.
Nil and empty secret slices are equivalent. Do not apply this set rule to
future ordered journey steps or other arrays without a new contract decision.

Hash **the entire object above** with SHA-256. Including the normalization
version inside the hashed material separates this domain from raw YAML hashes
and from future normalization versions. Schema version, kind, configuration
name, every declared scope, source, target field and logical secret reference
are bound. The digest does not bind provider/vault resolutions, policies,
workflow/controller versions, backup identity, evidence or a future execution
plan; none of those is in this configuration contract.

YAML comments, mapping-key order, formatting, equivalent accepted quoting and
line endings have no semantic effect after strict decoding. Reordering secret
references has no effect. Any change to an included value changes the canonical
material; SHA-256's ordinary collision assumptions apply to the digest.

## Compatibility, disclosure and execution

The private projection is frozen by this specification and golden vectors.
Adding a public model field must not silently add it to this representation.
A future API containing additional meaning requires an explicit normalization
version and migration; old and new digests are never interchangeable merely
because they use SHA-256. This version accepts only the existing configuration
API/kind. Invalid or unsupported versions fail before a digest is produced.

The function performs no filesystem/network operation, secret-value lookup,
provider/AI call, clock read or cloud mutation. The result omits canonical
material and declared names/aliases/scopes. Nevertheless, a deterministic digest
is **correlation metadata, not anonymization**: someone who can guess a small
configuration can compute its digest. Disclosure still follows the project's
data policy. It is not a signature, approval, authoritative scope, readiness
proof, unique run ID or authorization to execute recovery.

The CLI's existing `inputSHA256` remains a hash of exact original bytes and has
different semantics. CLI adoption needs a separately reviewed consumer change
after producer publication; future planning must freeze all relevant contracts
and resolved inputs independently.

## Golden vectors and acceptance

`testdata/normalization/v1alpha1/` contains hand-authored canonical exercise and
restore JSON and independently computed SHA-256 vectors. The JSON fixture files
end in one LF for repository text conventions; that single terminator is
excluded from the canonical material. Tests compare exact canonical bytes and
known hashes, rather than computing the expected projection with production
mapping code. Changing an existing vector requires an explicit version/migration
review.

Acceptance includes equivalent YAML spellings, per-field semantic changes,
scope isolation, nil/empty sets, reference permutations, duplicate rejection,
zero output on failure, safe diagnostics, caller non-mutation and concurrent
determinism. Pure-contract qualification uses the pinned Go toolchain and the
library's combined race/statement-coverage suite. It does not qualify a cloud
adapter, actual recovery, immutable release or CLI adoption.
