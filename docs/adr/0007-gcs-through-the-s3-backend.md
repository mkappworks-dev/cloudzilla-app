# 7. Google Cloud Storage is reached through the S3 backend

Status: accepted, 2026-12-09

GCS is configured as `storage.backend: s3` with the `https://storage.googleapis.com` endpoint and HMAC keys, using GCS's
S3-compatible XML API. A native backend would add `cloud.google.com/go/storage` and its large dependency tree for four
operations the S3 client already performs. The costs we accept: no service-account or Workload Identity authentication,
no use under organisation policies that block HMAC keys, and a signing workaround for GCS rewriting `Accept-Encoding`.
