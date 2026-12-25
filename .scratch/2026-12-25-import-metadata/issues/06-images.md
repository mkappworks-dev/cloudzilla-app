# 06: Images copied into attachments

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (Images)

## What to build

- Find images in imported text, copy those of the source's own hosts, rewrite the links.
- Private github.com images through the short-lived URLs of the rendered body.

## Files

- `internal/service/attachment_service.go`, new `internal/service/import_images.go`

## Acceptance criteria

- [ ] An image on another site is never requested
- [ ] An image host that redirects to a private address is refused, and the text keeps its link
- [ ] The token is not sent to the image hosts
- [ ] Something that isn't an image, or is too large, keeps its link and is a problem in the report
- [ ] The attachment sweep doesn't take a copied image
