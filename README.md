# portkey-krm-extensions

Kubernetes kinds for the Portkey AI gateway configuration that Portkey's own
Terraform provider (`portkey-ai/portkey`) manages through the Admin API:
workspaces, their members and default guardrails; user invites and SCIM
group mappings; API keys; integrations, the workspaces that may use them
and the providers made from them; configs, guardrails, rate-limit and
usage-limit policies, prompt collections and secret references; MCP
integrations, their capabilities and workspace access. It also has kinds for
what the provider does not manage: MCP servers and who may use them, access
policies, self-hosted gateways, labels, users and virtual keys. Portkey
publishes no Kubernetes operator.

By the numbers: `portkey-ai/portkey` 0.4.0 has 23 resources. Of this
repository's **45 kinds**, 23 stand in for all 23 of them; the other 22 are for
API resources it has no type for. `docs/coverage` counts the whole API: every
resource has a kind. A test asks for one, or for a reason in
`docs/coverage/priority.csv`, when a new spec adds a resource.

**Readiness:** every kind is `fake`: proven against the fake API built from
`types.yaml` (`TestEveryKindOnFake`, and the rehearsal cassettes in
`hack/fake/cassettes`), not yet against the real API. The live tests wait on
a test organization's Admin API key (`hack/live/live.yaml`).

## How it works

The kinds are generated from Portkey's OpenAPI spec
([Portkey-AI/openapi](https://github.com/Portkey-AI/openapi), MIT, pinned to
a commit in `hack/gen/vendor.yaml`) by
[krm-rest-runtime](https://github.com/highfivelabs/krm-rest-runtime)'s
generator, which keeps the API resources that stand in for a Terraform
resource (`hack/gen/terraform-gaps.json`) and those `vendor.yaml`'s
`apiKinds` names, and writes:

- `types.yaml`: per kind, its API calls, path parameters and Terraform equivalents
- `config/crds/`: one CRD per kind, its spec the API's request body
- `zz_generated.report.md`: the full list

Portkey's spec is OpenAI's spec plus Portkey's own control plane. Only the
control plane (the Admin API) holds configuration; the gateway's inference
and data-plane paths (chat, completions, files, batches, assistants, vector
stores...), logs and analytics are left out (`excludePathPrefixes` in
`hack/gen/vendor.yaml`).

`hack/gen/vendor.yaml` holds the corrections the spec alone can't give
(which path a Terraform type stands for, an API key made on a path naming
its type, a workspace deleted with its name in the body, a provider's
workspace in every call's query, one workspace's entry in an integration's
access list, credentials a read answers masked). `hack/gen/kinds/` holds the
kinds the generator can't pair from the spec: `WorkspaceMember` (added in a
list and answered with nothing), `ScimWorkspaceMapping` (found in a list)
and `WorkspaceDefaults` (part of the workspace's own update). Each kind's
calls were checked against the ones the provider makes. `hooks.go` puts what
Portkey answers in another shape than it takes in the spec's shape, so that
the two can be compared.

One generic manager (`cmd/manager`) runs every kind on krm-rest-runtime's
reconciler: it creates the resource, reads it back every 10 minutes and puts
back anything changed outside Kubernetes, and deletes it with the object.
Spec fields keep the API's own names, so Portkey's API reference applies
field for field. Path parameters are spec fields too.

Field descriptions come from the OpenAPI spec, never from the Terraform
provider.

Settings that always exist (`McpIntegrationCapabilities`,
`WorkspaceDefaults`) are taken over and updated, never deleted: deleting the
object leaves them as they are. Deleting an `IntegrationWorkspaceAccess` or
`McpIntegrationWorkspaceAccess` disables that workspace's access, as the
provider does.

`OrganisationDefaults` and `WorkspaceSecuritySettings` change account-wide
settings and are abandon-only: deleting the object never restores the
previous values. Note them down before applying one. An `ApiKey`'s key is answered once, by the create: set
`spec.writeSecretRef.name` to have it written to a Secret.

## Install

```sh
kubectl kustomize config/default | KO_DOCKER_REPO=<registry> ko resolve -f - | kubectl apply --server-side -f -
```

Then, in each namespace that manages Portkey resources, a Secret with
`apiKey` (an Admin API key, sent as `x-portkey-api-key`) and a Connection
named `default` (`config/samples/connection.yaml`). A self-hosted control
plane: set the Connection's `baseURL` to it. Objects use the Connection
unless `spec.connectionRef.name` names another. Secret values (an
integration's `key`, a secret reference's `auth_config`) go in a Kubernetes
Secret, not the spec: `spec.secretRefs: {<field>: {name, key}}` fills that
body field.

To run only some API groups, install those groups' CRDs from `config/crds`
and pass `--groups` to the manager.

A workspace with a member and default guardrails:

```yaml
apiVersion: workspace.portkey.hfl.dev/v1alpha1
kind: Workspace
metadata:
  name: search
spec:
  name: search
---
apiVersion: workspace.portkey.hfl.dev/v1alpha1
kind: WorkspaceMember
metadata:
  name: search-alice
spec:
  workspaceID: ws-search-1a2b3c
  userID: 7f3c1e52-0000-4000-8000-000000000000
  role: manager
---
apiVersion: workspace.portkey.hfl.dev/v1alpha1
kind: WorkspaceDefaults
metadata:
  name: search
spec:
  workspaceID: ws-search-1a2b3c
  input_guardrails: [pg-pii-check-abc123]
```

The kinds and their calls are in `zz_generated.report.md`.

## MCP servers, access and gateways

These have no Terraform type.

| Kind (`<group>.portkey.hfl.dev/v1alpha1`) | What it manages |
| --- | --- |
| `mcp` `McpServer` | A workspace's own instance of an `McpIntegration` |
| `mcp` `McpServerCapabilities` | Which of a server's tools, prompts and resources are on |
| `mcp` `McpServerUserAccess` | Who may use a server |
| `access` `AccessPolicy` | Which users, groups and agents may use which servers and providers |
| `guardrail` `GuardrailMcpServers` | The MCP servers a guardrail runs on |
| `gateway` `GatewayDeployment` | A self-hosted gateway, registered with the control plane |
| `egress` `EgressAllowlistEntry` | A domain requests may go to |
| `label` `Label`, `prompt` `PromptVersionLabel` | A label, and the one a prompt's version has |
| `user` `User` | The role of someone in the organisation |
| `virtual` `VirtualKey` | A provider's key, stored in Portkey |

**Keys shown once.** A `GatewayDeployment` must name a Secret in
`spec.writeSecretRef`: Portkey answers the gateway's token only when it makes
the deployment, with the registry credentials if the organisation has them.

**Whole lists.** `GuardrailMcpServers`, and a deployment's
`workspaces_allowed` and `jwt_subs_allowed`, are the whole list: what is not in
the spec is taken off. Emptying `workspaces_allowed` lets a deployment serve
every workspace. `McpServerCapabilities` and `McpServerUserAccess` change only
the entries they name, and leave them as they are when the object is deleted.

**Deleting.** A `User` is a person's place in the organisation, a
`GatewayDeployment` is what its gateway gets its configuration from, and a
`VirtualKey` holds a key Portkey never shows again. Each is deleted at Portkey
only if the object carries `krm.hfl.dev/deletion-policy: delete`.

## Organisation settings

| Kind (`organisation.portkey.hfl.dev/v1alpha1`) | What it sets |
| --- | --- |
| `OrganisationSettings` | Name, time zone and the gateway addresses the dashboard shows |
| `OrganisationAuthSettings` | How people sign in, SSO among it |
| `OrganisationJwtSettings` | The keys that JWT bearer tokens are checked with |
| `OrganisationScimSettings` | SCIM, and whether only its users may sign in |
| `OrganisationPermissions` | What managers and members may see and change |
| `OrganisationEncryption` | The KMS key Portkey encrypts with |
| `OrganisationGatewaySecurity` | Whether requests may carry a config of their own |
| `OrganisationGatewayEnforcement` | Cache lifetime, debug logs, and Portkey's own gateway |
| `OrganisationMetadataEnforcement` | The metadata users' API keys must have |
| `OrganisationUserApiKeyEnforcement` | How many API keys users have, and for how long |
| `OrganisationLogExportEnforcement` | What log exports leave out |

Each is one for the whole organisation, so make one object of each at most.
Only the fields in the spec are set. Deleting the object leaves the settings as
they are, and does not bring earlier ones back: note them down first.

Some can keep people out: turning off the way they sign in, or allowing only
SCIM's users. Keep another way in until the new one works.

Enabling SCIM needs a Secret in `spec.writeSecretRef`, because Portkey shows
the token only once. Where SCIM is on already no token is made: disable it and
enable it again to get one, which ends the old one. Deleting the object
deletes the Secret too, while SCIM stays on, so copy the token to where your
identity provider keeps it first.

## Not covered

<!-- BEGIN generated: not covered (krmgen.py, from vendor.yaml hardBlocks and draftNotes) -->
Every one of the 23 Terraform gap types has a kind.
<!-- END generated: not covered -->

## For agents (MCP)

`cmd/mcp` serves this repository's kinds over the Model Context Protocol
(stdio), from `types.yaml`, `config/crds` and the live tests' records.
`.mcp.json` registers it, so an agent session opened in this repository has
it without setup. Elsewhere, run it from the repository root:

```sh
go run ./cmd/mcp
```

Nothing it does reaches the real API. krm-rest-runtime's README ("For
agents") has the details.

## Regenerate

```sh
hack/gen/generate.sh             # needs python3 + pyyaml, and krm-rest-runtime beside this repo
go test ./...
```

To move to a new spec: change its commit in `hack/gen/vendor.yaml` and
`hack/gen/fetch-specs.sh`, delete `hack/gen/specs/`, and regenerate. To move
to a new provider release: change `tf_version` in
`hack/gen/terraform-gaps.json` (and its list of resources), run
krm-rest-runtime's `gen/tfschema.py hack/gen/vendor.yaml`, and regenerate.

## Licence

Apache-2.0. The OpenAPI spec is Portkey's, under MIT; the field
descriptions in `config/crds` and `hack/gen/kinds` are taken from it.
