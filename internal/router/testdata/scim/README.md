# SCIM request bodies

The `entra-*` and `okta-*` files are copied verbatim from the identity providers' documentation on 2026-12-26. The
`authentik-*` files are what authentik 2026.11.1 sent to Cloudzilla that day, reformatted. Tests replace only the IDs.

| Files                                                                                                                                                     | Source                                                                                                                         |
| --------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `entra-user-create*`, `entra-user-patch-email-name`, `entra-user-patch-username`, `entra-user-disable`, `entra-group-*` except the two below              | <https://learn.microsoft.com/en-us/entra/identity/app-provisioning/use-scim-to-provision-users-and-groups>                     |
| `entra-user-disable-string`, `entra-user-patch-many`, `entra-user-patch-pathless`, `entra-group-remove-member-legacy`, `entra-group-remove-member-filter` | <https://learn.microsoft.com/en-us/entra/identity/app-provisioning/application-provisioning-config-problem-scim-compatibility> |
| `okta-*`                                                                                                                                                  | <https://developer.okta.com/docs/api/openapi/okta-scim/guides/scim-20/>                                                        |
