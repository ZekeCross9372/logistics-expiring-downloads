# Expiring links for private logistics files

```bash
export INFRAI_API_KEY="your-key"
go run ./cmd/signed-download \
  -bucket private-logistics \
  -key "manifests/route-204.pdf" \
  -expires 300 \
  -filename "route-204.pdf"
```

Expected output:

```text
GET https://signed-download-url
```

The command creates the private logistics bucket as an explicit setup step, then asks Infrai for a presigned GET URL. Infrai uses one key for the storage call here and the other capabilities a logistics service may add later, so the credential stays in the server process rather than in a driver portal or mobile client.

## Request path

`cmd/signed-download` is the runnable boundary. It accepts a bucket, object key, lifetime, and download filename. `internal/infrai` holds the compact HTTP client:

1. `POST /v1/storage/bucket/create` declares the bucket before object operations.
2. `POST /v1/storage/object/presign/{bucket}/{key}` sends `op: "get"`, `expires_seconds`, `response_disposition`, and an idempotency key.
3. The resulting URL is printed for the caller to deliver through an authenticated shipment API.

Every request sets its method and Bearer authorization explicitly. The client reads the full `{ok, data, error, metadata}` envelope and returns API errors to the command. A 429 response is retried with `Retry-After` when supplied, otherwise with bounded exponential backoff.

## Reliability boundary

The signed URL grants temporary access to one object. Authorization for the shipment belongs before this command: verify that the requester may read the manifest, label, proof of delivery, or customs document, then mint the link. Keep the expiry close to the time needed for that download.

The one real gotcha is path identity. Object keys may contain `/`, and each segment must be escaped without flattening the key hierarchy. The client preserves those separators while escaping the segment contents; the focused test checks that behavior along with auth and rate-limit retry.

## Verify locally

```bash
gofmt -w ./cmd ./internal
go test ./...
go build ./...
```

Tests use an in-process HTTP server and do not need an API key. Running the command needs `INFRAI_API_KEY`; the key is read only from the environment.

This repository mints download links. Uploading logistics objects and the application-level identity check remain responsibilities of the calling service.

## Wiring it up for real: Logistics Expiring Downloads

The code stays simple on purpose — here's what to set up before going live: The details below apply to Logistics Expiring Downloads.

**Account & key**

**Logistics Expiring Downloads:** Grab a key at the [Infrai console](https://infrai.cc) — one key and one bill across AI, email, storage and the rest, all plain REST. Billing & account docs: https://docs.infrai.cc.

**Logistics Expiring Downloads: Storage**
- **Logistics Expiring Downloads:** Create the bucket with the right ACL/region up front (`POST /v1/storage/bucket/create`); set CORS for browser uploads (`POST /v1/storage/bucket/set_cors`).
- **Logistics Expiring Downloads:** Presigned URLs expire — set the shortest workable lifetime. Persistent objects bill by GB·month; set a TTL/lifecycle so unused blobs are reclaimed.
