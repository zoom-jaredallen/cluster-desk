# Signed Marketplace listings

Discover reads the signed application directory with `signed=true`. The illustrated collections, extension viewers and controller catalog remain separate. Existing Helm releases retain their management routes. Selecting **Install** opens reviewed setup. Changes reach a cluster only after the final review and confirmation.

## Publish display metadata

Prepare a UTF-8 `applications/<repository>/cards.json` beside the signed root. Use the following structure with the actual lowercase SHA-256 digests of the exact files, including any trailing newline.

```json
{
  "apiVersion": "marketplace.clusterdesk.local/presentation/v1alpha1",
  "rootDigest": "sha256:<root.json digest>",
  "cards": [
    {
      "id": "example",
      "digest": "sha256:<current package digest>",
      "website": "https://example.org/",
      "description": "Browse your media library.",
      "tags": ["Entertainment"],
      "iconDigest": "sha256:<icon digest>"
    }
  ]
}
```

1. Take each ID, version digest, official project website and short description from the reviewed package. Keep descriptions to one or two sentences and at most 320 bytes. Check HTTPS destinations manually. Credentials, port overrides, redirects encoded in query parameters and fragments are excluded.
2. Use the package categories as primary filters. Add up to six optional tags of at most 48 bytes each. Search includes the name, ID, publisher, description, categories and tags. Use a consistent vocabulary across apps.
3. Check mark usage for the intended audience. Record the source URL, hash, attribution, permitted use and review date in the asset register. Store approved static PNG or JPEG files at `blobs/sha256/<hex>` within the local repository. Each file must be at most 64 KiB and 512 × 512 pixels. Omit the digest for unapproved marks. Missing or rejected assets use a neutral icon.
4. Set the optional `blocked` field to a short explanation for a pending offer. This suppresses the setup action. Keep unqualified packages outside installation policy. Only the server's cluster and namespace checks can authorize installation.
5. Sign the exact JSON bytes with the root publisher's Ed25519 key off-cluster. Store the standard base64 signature in `cards.json.sig`. Limit the file to 2 MiB and 4,096 distinct IDs. Mount the sidecar, signature and icons alongside the corresponding root, shards and packages. Preserve the original signed files and qualification grants.
6. Check directory results, filtered categories, icon digests and detail links under the intended identity. Verify a qualified plan and a blocked plan before testing confirmation. For rollback, restore the previous immutable repository mount and matching host version.

The host verifies the same publisher key and root digest, then matches the offered ID and package digest. Older chart pins do not inherit a newer package's mark. Missing or invalid display metadata leaves verified inventory available. A sidecar can be replaced independently for a given root, so it cannot serve as an authorization mechanism. Remove withdrawn icon blobs from the mounted repository as well.
