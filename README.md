# Platform Mesh search provider

This repository provides resource search for Platform Mesh. The **search-operator** discovers bound resource schemas in kcp, creates organization-specific OpenSearch indices, and indexes resources with their authorization context. The **search-service** exposes `/rest/v1/search` and filters results using the caller's OpenFGA permissions.

Installing a running provider requires both applications, an OpenSearch backend, and configuration in your Platform Mesh kcp workspaces. The Helm charts deploy the applications. Warning: they do not install OpenSearch or register the provider in kcp.

## Prerequisites

- A running Platform Mesh installation with kcp, organization workspaces under `root:orgs`, and the account/IAM controllers populating `AccountInfo` resources and OpenFGA authorization data (standard Platform Mesh setup).
- Access to the hosting Kubernetes cluster and administrative access to the relevant kcp workspaces.
- Helm 3 with OCI support and `kubectl`. The Kubernetes cluster must be able to pull the search application images.
- OpenSearch reachable from both applications, with persistent storage and credentials that allow the operator to manage indices, mappings, aliases, and documents, and the service to query them.
- The Platform Mesh OpenFGA gRPC endpoint reachable from the service. Each organization needs an OpenFGA store named after the organization, with its authorization models and relationship tuples populated (standard Platform Mesh setup).
- Gateway API CRDs and the Platform Mesh `k8sapi-gateway`, plus DNS and TLS for your portal domain and organization subdomains if Search should be exposed.

The examples below use Kubernetes namespace `platform-mesh-system`, provider workspace `root:providers:search`, and organization `acme` at `root:orgs:acme`. Replace these with your installation's names and addresses. The operator currently assumes organizations live under `root:orgs`.

## 1. Provision OpenSearch

Install OpenSearch independently, for example using the [upstream Helm chart](https://opensearch-project.github.io/helm-charts/), or use an existing cluster. Configure storage, resources, credentials, and TLS before starting the search applications. Both applications must connect to the same backend.

How OpenSearch is configured is up to the consumer. It can be single-node, sharded, with or without Security and ML plugins etc.

For lexical search, no ML model is necessary. For semantic search, register and deploy an appropriate OpenSearch ML model and set `opensearch.semanticModelId` on the operator before declaring semantic fields in a `SearchConfig`. Enabling ML Commons alone does not install a model.

## 2. Register the provider in kcp

Create `root:providers:search` using your Platform Mesh workspace provisioning mechanism (can be done via `kcp.extraWorkspaces` in the `platform-mesh.yaml`).

Apply the schemas and export from this checkout to that workspace, with a kubeconfig whose current context targets `root:providers:search`:

```sh
kubectl --kubeconfig search-provider-admin.kubeconfig apply \
  -f search-operator/config/resources/apiresourceschema-searchconfigs.search.platform-mesh.io.yaml \
  -f search-operator/config/resources/apiresourceschema-searchindices.search.platform-mesh.io.yaml
kubectl --kubeconfig search-provider-admin.kubeconfig apply \
  -f search-operator/config/resources/apiexport-search.platform-mesh.io.yaml
```

These manifests register `SearchConfig` and `SearchIndex` through the `search.platform-mesh.io` APIExport. Applying the Kubernetes CRDs to the hosting cluster does not make these APIs available in kcp consumer workspaces.

**Match schemas to the deployed release and kcp version.** This checkout uses `apis.kcp.io/v1alpha2` for the APIExport and the resource plural `searchindices`. SAP uses `v1alpha1` export with `latestResourceSchemas` and the plural `searchindexes`. Its manifests must be adapted when running this checkout. Keep the APIExport schema references, schemas, application images, and service resource configuration consistent.

### Grant access to indexed resources

The supplied APIExport declares the two search APIs but has no permission claims. Extend it with claims for every resource the operator should index, and for supporting metadata it needs through the virtual workspace, such as `accountinfos.core.platform-mesh.io` and `logicalclusters.core.kcp.io`. Consumers must accept these claims on their search APIBinding. This can be automated via default bindings with custom workspace types.

For a resource exported by another provider, use that provider's **current** APIExport identity hash. For example, obtain the core provider identity from its workspace:

```sh
kubectl --kubeconfig core-provider-admin.kubeconfig get apiexport core.platform-mesh.io \
  -o jsonpath='{.status.identityHash}'
```

Example fragment to merge into the search APIExport's `spec`:

```yaml
permissionClaims:
  - group: core.platform-mesh.io
    resource: accounts
    identityHash: <core-export-identity-hash>
    verbs: [get, list, watch]
    defaultSelector:
      matchAll: true
  - group: core.platform-mesh.io
    resource: accountinfos
    identityHash: <core-export-identity-hash>
    verbs: [get, list, watch]
    defaultSelector:
      matchAll: true
  - group: core.kcp.io
    resource: logicalclusters
    verbs: [get, list, watch]
    defaultSelector:
      matchAll: true
```

Add a claim for each additional searchable resource with its plural name, API group, and owning export's identity hash. These examples use the `v1alpha2` claim format with explicit verbs and selectors; the older `v1alpha1` format uses `all: true` on export claims. Do not copy identity hashes from another Platform Mesh installation. Permission claims and kcp RBAC both need to allow access; a claim is not a replacement for the controller's credentials and permissions.

Ensure the provider workspace has an `APIExportEndpointSlice` named `search.platform-mesh.io` with populated endpoints. If your provisioning does not create it, apply this manifest there:

```yaml
apiVersion: apis.kcp.io/v1alpha1
kind: APIExportEndpointSlice
metadata:
  name: search.platform-mesh.io
spec:
  export:
    path: root:providers:search
    name: search.platform-mesh.io
```

## 3. Bind the search API into workspaces

Bind the search export in:

- `root:orgs`, where this operator stores the organization-specific `SearchIndex` objects.
- Each organization and descendant workspace whose resources should be indexed. Those workspaces must also bind the exports that supply the searchable resources.
- Resource provider workspaces that should author optional `SearchConfig` objects alongside their `APIResourceSchema` objects. Provider workspaces are outside `root:orgs` and are skipped for organization indexing.

Apply a binding like this to each target workspace, adapting the API version to your kcp version:

```yaml
apiVersion: apis.kcp.io/v1alpha2
kind: APIBinding
metadata:
  name: search.platform-mesh.io
spec:
  reference:
    export:
      path: root:providers:search
      name: search.platform-mesh.io
  permissionClaims:
    - group: core.platform-mesh.io
      resource: accounts
      identityHash: <core-export-identity-hash>
      verbs: [get, list, watch]
      selector:
        matchAll: true
      state: Accepted
    - group: core.platform-mesh.io
      resource: accountinfos
      identityHash: <core-export-identity-hash>
      verbs: [get, list, watch]
      selector:
        matchAll: true
      state: Accepted
    - group: core.kcp.io
      resource: logicalclusters
      verbs: [get, list, watch]
      selector:
        matchAll: true
      state: Accepted
```

Accept the claims appropriate to each workspace, including claims for any additional searchable resources. Check that the binding reaches `Bound` and that required claims are accepted. Use `WorkspaceType.spec.defaultAPIBindings` to provision bindings automatically in future organization and account workspaces. Apply bindings separately to existing workspaces.

## 4. Provide application credentials

Both applications need a kcp kubeconfig targeting `root:providers:search`, whose server address and certificate trust work from inside Kubernetes. Store each kubeconfig in a Secret in the application namespace with the key **`kubeconfig`**. The chart mounts this key as `/api-kubeconfig/kubeconfig`.

The Hyperspace setup asks the Platform Mesh operator to generate these connections through this fragment of the `PlatformMesh` resource:

```yaml
spec:
  kcp:
    extraProviderConnections:
      - path: root:providers:search
        secret: search-operator-kubeconfig
        namespace: platform-mesh-system
        external: false
        adminAuth: true
      - path: root:providers:search
        secret: search-service-kubeconfig
        namespace: platform-mesh-system
        external: false
        adminAuth: true
```

That implementation uses administrative credentials. If you supply scoped credentials instead, grant the operator access to the APIExport endpoint slice and virtual workspace, read access to bindings, schemas, configurations, workspaces, logical clusters, `AccountInfo`, and searchable resources, and write access to SearchIndex objects, status, and finalizers. It also reads provider and consumer workspaces directly. The service needs to read SearchIndex objects in `root:orgs`, resolve organization Workspace objects there, and create TokenReviews in the configured validation workspace.

The hosting-cluster RBAC installed by Helm does not grant these permissions on the separate kcp API server.

Alternatively, create the kubeconfig Secrets from prepared files using your hosting-cluster context:

```sh
kubectl -n platform-mesh-system create secret generic search-operator-kubeconfig \
  --from-file=kubeconfig=search-operator.kubeconfig
kubectl -n platform-mesh-system create secret generic search-service-kubeconfig \
  --from-file=kubeconfig=search-service.kubeconfig
```

## 5. Install the operator and service

Save these as separate values files. Set image tags to the application release matching your schemas.

`operator-values.yaml`:

```yaml
image:
  tag: <application-release-tag>
kubeconfigSecret: search-operator-kubeconfig
apiExportEndpointSliceName: search.platform-mesh.io
searchableResources: "core.platform-mesh.io/v1alpha1/Account,core.platform-mesh.io/v1alpha1/AccountInfo"
opensearch:
  url: https://opensearch-cluster-master.platform-mesh-system.svc.cluster.local:9200
  username: admin
  passwordSecretName: opensearch-admin-auth
  passwordSecretKey: password
  insecure: false
  indexNamePrefix: pm-orgs
```

`searchableResources` is a comma-separated list of **`group/version/Kind`** entries. Add each type you want to index. An empty list starts no resource indexing controllers, even if SearchIndex objects are created. Each type also needs an accepted export permission claim in its consumer workspaces.

`service-values.yaml`:

```yaml
image:
  tag: <application-release-tag>
kubeconfigSecret: search-service-kubeconfig
localDevelopment:
  enabled: false
opensearch:
  url: https://opensearch-cluster-master.platform-mesh-system.svc.cluster.local:9200
  username: admin
  passwordSecretName: opensearch-admin-auth
  passwordSecretKey: password
  insecure: false
openfga:
  grpcAddr: openfga.platform-mesh-system.svc.cluster.local:8081
searchIndex:
  workspacePath: root:orgs
  orgWorkspacePath: root:orgs
  tokenReviewWorkspacePath: root:orgs:acme
  group: search.platform-mesh.io
  version: v1alpha1
  resource: searchindices
search:
  baseDomain: portal.example.com
```

`searchIndex.workspacePath` points directly to `root:orgs`, where this checkout creates indices. Explicitly set `resource: searchindices`: the current service chart default is `searchindexes`. Choose a `tokenReviewWorkspacePath` configured to validate the JWTs issued by your installation's identity provider; the Hyperspace setup uses its organization workspace. This path controls token validation, not where SearchIndex objects are stored.

Use trusted OpenSearch certificates with `insecure: false`. The reference setup uses self-signed demo certificates and sets `insecure: true` on both clients. That setting skips certificate verification.

Install from the checkout:

```sh
helm dependency build charts/search-operator
helm dependency build charts/search-service
helm upgrade --install search-operator ./charts/search-operator \
  --namespace platform-mesh-system --create-namespace -f operator-values.yaml --wait
helm upgrade --install search-service ./charts/search-service \
  --namespace platform-mesh-system -f service-values.yaml --wait
```

Published charts are available under `oci://ghcr.io/platform-mesh/contrib-search/helm-charts/search-operator` and `oci://ghcr.io/platform-mesh/contrib-search/helm-charts/search-service`; use `--version <chart-release-version>` when installing them. In an umbrella chart, nest the values under the `search-operator` and `search-service` dependency aliases.

## 6. Route requests and configure authorization

The service chart creates an HTTPRoute attached to `k8sapi-gateway` in the release namespace. It routes `/rest/v1/search` for `search.baseDomain` and `*.search.baseDomain` to the service on port `8080`. If your gateway uses a different name or namespace, adapt the route and any required cross-namespace permissions.

Clients must call an organization host, such as `https://acme.portal.example.com/rest/v1/search`, with an `Authorization: Bearer <JWT>` header. Preserve both the original Host and Authorization header through your proxy. The service extracts the organization from the first hostname label and the OpenFGA user from the JWT's `email` claim by default. The OpenFGA store name must match that organization, and the stored user identities must match the token identities.

The current account authorization defaults are object type `core_platform-mesh_io_account` and relation `member`; returned resources are also checked for `get` access. Ensure your IAM models and tuples support these checks. Keep `localDevelopment.enabled: false` for a deployed provider so requests undergo kcp token validation.

A search UI is optional. To integrate one with the portal, add a suitable `ContentConfiguration` and point its API URLs at the organization-specific search route. The backend charts do not deploy a frontend.

## 7. Customize searchable fields (optional)

Create a SearchConfig in the workspace that owns the resource schema. Its name must match the full APIResourceSchema name, including its version prefix:

```yaml
apiVersion: search.platform-mesh.io/v1alpha1
kind: SearchConfig
metadata:
  name: <api-resource-schema-name>
spec:
  apiResourceSchemaRef:
    name: <api-resource-schema-name>
  exactFields:
    - spec.tags
  excludedFields:
    - spec.internalNotes
```

Choose fields that exist in your schema. Without a SearchConfig, schema leaf fields become default searchable fields. `exactFields` become filterable fields; `excludedFields` are omitted from the declared field lists. Use `semanticFields` only after configuring the operator's ML model. The operator also stores the resource payload for full-text search, so `excludedFields` is not a mechanism for redacting sensitive data from the indexed document.

## Verify the installation

Check application rollouts and logs on the hosting cluster:

```sh
kubectl -n platform-mesh-system get deployments,pods
kubectl -n platform-mesh-system logs deployment/search-operator
kubectl -n platform-mesh-system logs deployment/search-service
kubectl -n platform-mesh-system get httproute search-service -o yaml
```

Use the actual deployment and route names if your chart naming configuration changes them. Check the HTTPRoute's `Accepted` and `ResolvedRefs` conditions. Application `/healthz` and `/readyz` endpoints confirm process readiness; an authorized query verifies the complete installation.

Using workspace-specific kcp kubeconfigs, verify registration and index creation:

```sh
kubectl --kubeconfig search-provider-admin.kubeconfig get apiexport search.platform-mesh.io -o yaml
kubectl --kubeconfig search-provider-admin.kubeconfig get apiexportendpointslice search.platform-mesh.io -o yaml
kubectl --kubeconfig acme-admin.kubeconfig get apibinding search.platform-mesh.io -o yaml
kubectl --kubeconfig orgs-admin.kubeconfig get searchindices.search.platform-mesh.io -o yaml
```

Expect a SearchIndex per organization and bound resource type in `root:orgs`, with `spec.organizationClusterID` identifying the organization and a populated `status.indexName`. Create or update a configured resource in a bound account workspace, then query with a token for a user who can read it:

```sh
curl --fail-with-body \
  -H "Authorization: Bearer ${SEARCH_TOKEN}" \
  'https://acme.portal.example.com/rest/v1/search/resources'
curl --fail-with-body \
  -H "Authorization: Bearer ${SEARCH_TOKEN}" \
  'https://acme.portal.example.com/rest/v1/search?q=example&resource=accounts'
```

| Symptom | Check |
| --- | --- |
| Operator cannot start | Kubeconfig Secret/key, in-cluster kcp address and trust, endpoint slice endpoints, OpenSearch connectivity and credentials. |
| No SearchIndex objects | Search API bound in `root:orgs` and consumer workspaces; searchable provider bindings are `Bound`; operator can read their schemas and resolve the organization. |
| Indices exist but have no documents | `searchableResources`, accepted permission claims and identity hashes, resource availability, and `AccountInfo` origin metadata. |
| Service reports index unavailable | `searchIndex.workspacePath`, `searchIndex.resource`, schema/image compatibility, and populated `status.indexName`. |
| Authentication fails | Bearer token, JWT issuer and email claim, TokenReview workspace configuration and permissions. |
| Results are empty or authorization fails | Organization hostname, matching OpenFGA store, models and tuples, account membership, resource `get` permission, and indexed authorization context. |
| Route is unreachable | DNS/TLS, gateway name and namespace, HTTPRoute conditions, and preserved request Host. |

## Reference implementation and further reading

This guide was informed by the Hyperspace Portal setup in `charts/` and `platform-mesh-stacks/`:

- `charts/charts/platform-mesh-app/templates/platform-mesh.yaml`: provider workspace and generated kubeconfig connections.
- `charts/charts/kcp-resources/templates/root/providers/search/`: search APIExport, schemas, and permission claims.
- `charts/charts/kcp-resources/templates/root/orgs/`: default search APIBindings in organization and account workspace types.
- `platform-mesh-stacks/templates/apps/opensearch.yaml`: backend, persistent storage, credentials, and internal user provisioning.
- `platform-mesh-stacks/templates/apps/platform-mesh-app.yaml`: operator/service values and routing domain.

These paths belong to the separate `hyperspace-portal` repository. Its Argo CD, secret management, organization names, and identity hashes are implementation-specific.

See the local [operator values](charts/search-operator/values.yaml), [service values](charts/search-service/values.yaml), [search-service API documentation](search-service/README.md), [search architecture](rfc/001-search-architecture.md), and [authorization design](adr/002-search-authorization.md) for more detail.
