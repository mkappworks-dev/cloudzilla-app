# 9. The S3 API is the only object storage protocol

Status: accepted, 2026-12-09

Object storage means `storage.backend: s3` against AWS S3 or an S3-compatible server such as Cloudflare R2. Google Cloud
Storage is not supported: a native backend would add `cloud.google.com/go/storage` and its large dependency tree, and
its S3-compatible XML API needs a request-signing workaround that we could not test against a real bucket.
