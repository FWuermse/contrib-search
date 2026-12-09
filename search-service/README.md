> [!WARNING]
> This repository is under development and not ready for productive use. It is in an alpha stage. APIs and concepts may change on short notice, including breaking changes.

# Platform Mesh - search-service

## Description

The platform-mesh `search-service` provides a REST API to query resources indexed in OpenSearch and post-filter results through OpenFGA authorization checks.

The service is organization-aware and derives org context from the request host. It resolves the active SearchIndex in kcp (`root:providers:search` by default) and uses `status.indexName` as source of truth for the OpenSearch index.

## Features

- REST endpoints:
  - `GET /rest/v1/search`
  - `GET /rest/v1/search/resources`
  - `GET /rest/v1/search/filter-values`
- Free-text search in OpenSearch with cursor and page-based pagination
- OpenFGA post-filtering (`relation=get`) with fail-closed behavior for incomplete auth context
- Org-aware context + kcp token/org access pre-check
- SearchIndex-driven resource/field metadata:
  - `defaultFields` drive searchable fields
  - `filterableFields` drive exact-match filters
  - `semanticFields` drive semantic search when `mode=semantic`
- Health endpoints: `/healthz`, `/readyz`

## API

### Search endpoint

`GET /rest/v1/search?q=<query>&mode=<lexical|semantic>&limit=<n>&page=<n>&cursor=<opaque>&resource=<plural>&resources=<plural,...>&filter.<field>=<value>&filter.fga_role=<relation>&sort=<field>&order=<asc|desc>`

Query params:

- `q` (required): free-text query
- `mode` (optional): search mode; `lexical` by default, `semantic` to use OpenSearch neural search on configured semantic fields
- `resource` (optional for `lexical`, required for `semantic`): plural resource name; lexical mode can search across all resources, semantic mode must target a single resource
- `resources` (optional): comma-separated resource names used when `resource` is omitted
- `filter.<field>` (optional, repeatable): exact-match filters; requires `resource`
- `filter.fga_role` (optional, single value): restricts the account pre-filter to an arbitrary relation from the active OpenFGA account model, for example `owner`; requires an explicit target through `resource` or `resources`. An empty, repeated, malformed, or schema-unknown relation is rejected with `400 Bad Request`
- `sort` (optional): field to order results by instead of relevance; must be one of the target resource's `filterableFields`, or a `defaultFields` entry with a scalar type in `defaultFieldTypes`, and requires `resource` (or `resources`)
- `order` (optional): `asc` (default) or `desc`; requires `sort`
- `limit` (optional): default `20`, max `100`
- `page` (optional): 1-based result page using `limit` as the page size; used when `cursor` is omitted
- `cursor` (optional): opaque pagination cursor

If both `page` and `cursor` are provided, cursor-based pagination takes precedence.

Before querying OpenSearch, the service resolves the accounts the caller can access with OpenFGA `ListObjects` and
adds those exact account objects as an internal `filterable_fields.account_fga_object` filter. OpenSearch therefore
returns the page-based `totalCount` directly for the caller's accessible account scope. Returned hits are still
batch-checked with OpenFGA as a defense in depth measure.

By default, account access is resolved with the configured `--openfga-default-role`. When `filter.fga_role` is
provided, that relation is used for this request instead. The selected relation is also bound to the pagination
cursor, so a cursor cannot be continued with a different role.

Sorting is done by OpenSearch, so both page- and cursor-based pagination follow the requested order across pages.
Filterable fields sort on `filterable_fields.<field>` (keyword). Typed default fields sort on the
`default_fields.<field>.sort` subfield the search-operator maps for them: a case-insensitive keyword for strings,
and the native type for numbers, dates and booleans. Documents without a value sort last in both directions, and
ties fall back to relevance. Any other field, including objects, maps and arrays of objects, is rejected with
`400 Bad Request`. The sort is bound to the pagination cursor as well.

Semantic mode behavior:

- The service resolves the target resource's configured `semanticFields` from the active `SearchIndex`
- Semantic queries are built against `semantic_fields.<field>` entries from the indexed document
- If one semantic field is configured, the service emits a single OpenSearch `neural` query for that field
- If multiple semantic fields are configured, the service emits a `bool.should` query with one `neural` clause per semantic field
- If the target resource does not define any `semanticFields`, the request is rejected

Examples:

- Lexical search across all resources:
  - `GET /rest/v1/search?q=developer+portal`
- Lexical search within components in accounts where the caller is an owner:
  - `GET /rest/v1/search?q=developer+portal&resource=components&filter.fga_role=owner`
- Lexical search within components, combining account role and document filters:
  - `GET /rest/v1/search?q=developer+portal&resource=components&filter.fga_role=owner&filter.status=Ready`
- Semantic search within one resource:
  - `GET /rest/v1/search?q=developer+portal&resource=components&mode=semantic`
- Components sorted by display name, descending:
  - `GET /rest/v1/search?q=developer+portal&resource=components&sort=spec.displayName&order=desc`

Response shape:

- `results[]` with compact fields (`id`, `score`, `kind`, `name`, `namespace`, `apiGroup`, `apiVersion`, `workspacePath`, `clusterName`, `organizationId`, `organizationName`, `accountId`, `accountName`)
- `results[].resource` indicates which resource index produced the hit
- `source` containing the indexed document source per hit, including `default_fields`, `semantic_fields`, and `filterable_fields`
- `nextCursor` for cursor-based sequential continuation; omitted for page-based requests
- `totalCount` with the exact number of OpenSearch matches after account authorization pre-filtering for page-based
  requests; omitted for cursor-based requests

### Resource metadata endpoint

`GET /rest/v1/search/resources`

Returns all searchable resources for the org with:

- `resource`
- `defaultFields`
- `filterableFields`
- `semanticFields`

### Filter values endpoint

`GET /rest/v1/search/filter-values?resource=<plural>&field=<filterable>&q=<optional>&filter.<field>=<value>`

Returns distinct authorized values for one filterable field within a single resource.

### Errors

Every error response from all endpoints, from the auth middleware, and for unknown routes is an
[RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem details structure served as
`Content-Type: application/json`:

```json
{
  "type": "https://platform-mesh.io/problems/search/invalid-request",
  "title": "Invalid request",
  "status": 400,
  "detail": "filters require a resource",
  "instance": "/rest/v1/search",
  "category": "invalid_request",
  "requestId": "5a9f0f9c-1a1e-4a3c-9a0e-7c9c1f2b3d4e"
}
```

`category` and `requestId` are RFC 9457 extension members:

- `category` is the coarse, stable classification to branch on. It is a small closed set, so new problem
  types can be added without breaking callers that switch on it.
- `requestId` echoes the `X-Request-Id` of the request (generated when absent) and correlates the response
  with the service logs, which hold the underlying cause.

`type` identifies the specific problem and is the stable code to match on when `category` is too coarse.

| `category` | `type` (suffix of `https://platform-mesh.io/problems/search/`) | Status | Meaning |
| --- | --- | --- | --- |
| `invalid_request` | `invalid-request` | 400 | Query parameters are missing, malformed, or contradictory |
| `invalid_request` | `invalid-cursor` | 400 | The `cursor` is malformed or does not match the current query |
| `invalid_request` | `method-not-allowed` | 405 | The HTTP method is not allowed for this endpoint |
| `authentication` | `authentication-required` | 401 | Bearer token missing, malformed, or rejected |
| `authentication` | `authentication-unavailable` | 500 | The token could not be validated |
| `authorization` | `access-denied` | 403 | The caller may not access the requested resource |
| `authorization` | `authorization-unavailable` | 500 | Permissions could not be evaluated |
| `search_backend` | `search-backend-unavailable` | 500 | The search backend could not process the request |
| `search_backend` | `index-unavailable` | 500 | No search index is available for this organization |
| `upstream_timeout` | `upstream-timeout` | 500 | An upstream system timed out; the request is worth retrying |
| `not_found` | `not-found` | 404 | Unknown endpoint |
| `internal` | `internal-error` | 500 | Unclassified failure |

`detail` is human-readable and safe to surface to end users. For client errors it names the specific
problem; for backend failures it stays deliberately generic, because naming the failing component would
disclose the service's dependencies to unauthenticated callers. `instance` carries the request path only —
never the query string, which holds the caller's search terms and filters.

The problem set is defined once in `internal/httperr` and reused by every endpoint; `handleError` in
`internal/router` maps service errors onto it.

## Getting Started

### Requirements

- Go `1.26+` (see [go.mod](go.mod))
- Access to:
  - kcp API (for org access check + SearchIndex resolution)
  - OpenSearch
  - OpenFGA gRPC endpoint

### Run locally against a running Platform Mesh instance

Use a **kcp kubeconfig**, not the kubeconfig for the Kubernetes cluster hosting kcp, for the service's `--kubeconfig` flag. Platform Mesh can generate a dedicated `search-service-kubeconfig` Secret through `extraProviderConnections`; see [kubeconfig types and retrieval](../docs/installation.md#kubeconfig-types-and-retrieval) for how to obtain it and choose a reachable endpoint. Use the hosting-cluster kubeconfig for the port-forward commands below.

#### Port forwards

```sh
# Opensearch
kubectl --kubeconfig ~/.kube/config port-forward -n platform-mesh-system svc/opensearch-cluster-master 9200:9200
```

```sh
# OpenFGA
kubectl --kubeconfig ~/.kube/config port-forward -n platform-mesh-system svc/openfga 8081:8081
```

```sh
cp .env.example .env
```

Fill the values and run:

```sh
go run . serve \
  --kubeconfig ./search-service.kubeconfig \
  --is-local=true \
  --opensearch-url http://localhost:9200 \
  --openfga-grpc-addr localhost:8081
```

### Run locally

Example:

```bash
export OPENSEARCH_USERNAME=<username>
export OPENSEARCH_PASSWORD=<password>

go run . serve \
  --kubeconfig ./search-service.kubeconfig \
  --is-local=true \
  --opensearch-url http://localhost:9200 \
  --openfga-grpc-addr localhost:8081
```

### Local Development Mode (`--is-local=true`)

Use `--is-local=true` for local development to match the local behavior of `kubernetes-graphql-gateway`.

When enabled:

- org context is set to `--local-development-org`
- JWT claims are parsed for user/tenant context
- kcp JWT validation is bypassed

This is intended for local/dev usage only. Tokens are not signature- or claims-validated in this mode. Keep `--is-local=false` for production-like environments.

### Configuration flags

Main runtime flags (with defaults):

- `--port` (default: `8080`)
- `--user-claim` (default: `email`) JWT claim used as the OpenFGA user; must match the Security Operator setting
- `--opensearch-url` (default: `http://opensearch.platform-mesh-system.svc.cluster.local:9200`)
- `--opensearch-username` (default: value of env `OPENSEARCH_USERNAME`)
- `--opensearch-password` (default: value of env `OPENSEARCH_PASSWORD`)
- `--opensearch-insecure` (default: `false`)
- `--opensearch-timeout` (default: `10s`)
- `--openfga-grpc-addr` (default: `openfga:8081`)
- `--openfga-object-type` (default: `core_platform-mesh_io_account`)
- `--openfga-default-role` (default: `member`)
- `--batch-size` (default: `50`)
- `--searchindex-workspace-path` (default: `root:providers:search`)
- `--searchindex-org-workspace-path` (default: `root:orgs`)
- `--searchindex-group` (default: `search.platform-mesh.io`)
- `--searchindex-version` (default: `v1alpha1`)
- `--searchindex-resource` (default: `searchindices`)
- `--search-default-limit` (default: `20`)
- `--search-max-limit` (default: `100`)
- `--search-fetch-batch-size` (default: `100`)
- `--search-max-scanned-hits` (default: `1000`)
- `--is-local` (default: `false`) uses the configured local organization and bypasses kcp JWT validation
- `--local-development-org` (default: env `SEARCH_LOCAL_ORG`, fallback `local`) org used when `--is-local=true`

Global flags from `golang-commons` are also available (e.g. logging and kubeconfig related flags).

### Run tests

```bash
go test ./...
```

## Security Notes

- With `--is-local=false`, every search API request requires a valid bearer JWT. Missing, malformed, expired, or otherwise invalid tokens return `401 Unauthorized`.
- JWT signature and standard claims validation is delegated to the target organization's kcp authentication configuration. A kcp `403 Forbidden` response still proves that authentication succeeded; result authorization remains enforced by OpenFGA.
- The service uses the exact JWT claim configured by `--user-claim` as the OpenFGA user and rejects requests when that claim is missing, blank, or not a string.
- `--user-claim` must match the Security Operator setting so Search and Kubernetes authorization identify the caller consistently.
- With `--is-local=true`, the service only parses JWT claims and intentionally skips kcp validation. Never enable this mode in production.
- Search hits missing required authorization hierarchy fields are dropped (fail-closed).

## Releasing

Releases are performed via GitHub Actions workflows.

## Contributing

Contributions are welcome via pull requests in the Platform Mesh GitHub organization.

## Code of Conduct

Please refer to our [Code of Conduct](https://github.com/platform-mesh/.github/blob/main/CODE_OF_CONDUCT.md) for expected conduct when contributing.

<p align="center"><img alt="Bundesministerium für Wirtschaft und Energie (BMWE)-EU funding logo" src="https://apeirora.eu/assets/img/BMWK-EU.png" width="400"/></p>
