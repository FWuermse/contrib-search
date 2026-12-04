# Installation configuration examples

Follow the [README](../README.md) to install. These examples cover optional setup and customization.

## Generated credentials

Add to your existing `PlatformMesh` resource to generate the two kubeconfig Secrets. Create `root:providers:search` through your workspace provisioning first.

~~~yaml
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
~~~

This uses admin credentials. For scoped credentials, the operator needs resource watches, schema and workspace reads, and SearchIndex writes; the service needs SearchIndex and organization reads plus TokenReview creation. Grant these in kcp. Hosting-cluster RBAC does not grant kcp access.

## Default bindings

Add to each relevant organization/account `WorkspaceType`. Apply bindings separately to existing workspaces.

~~~yaml
spec:
  defaultAPIBindings:
    - path: root:providers:search
      export: search.platform-mesh.io
~~~

## Additional resource types

In `my-search/values.yaml`, add a claim using the owning provider's APIExport identity hash:

~~~yaml
coreIdentityHash: <core-export-identity-hash>
additionalPermissionClaims:
  - group: example.io
    resource: widgets
    identityHash: <widget-export-identity-hash>
~~~

In `my-search/operator-values.yaml`, add the matching GVK:

~~~yaml
searchableResources: "core.platform-mesh.io/v1alpha1/Account,core.platform-mesh.io/v1alpha1/AccountInfo,example.io/v1alpha1/Widget"
~~~

Reapply provider registration, consumer bindings, and the operator release using the README commands. The consumer must also bind the widget provider. The setup chart generates export claims and accepted binding claims using the kcp `v1alpha2` format.

## Searchable fields

Optional: bind the search API in the resource provider workspace, then apply a `SearchConfig` there. Use its full APIResourceSchema name and fields present in that schema:

~~~yaml
apiVersion: search.platform-mesh.io/v1alpha1
kind: SearchConfig
metadata:
  name: <api-resource-schema-name>
spec:
  apiResourceSchemaRef:
    name: <api-resource-schema-name>
  exactFields:
    - spec.tags
~~~

Without a SearchConfig, schema leaf fields are searchable. `exactFields` enables filtering. For `semanticFields`, first deploy an OpenSearch ML model and set `opensearch.semanticModelId` on the operator. `excludedFields` does not redact the stored resource payload.

## Troubleshooting

~~~sh
kubectl -n platform-mesh-system logs deployment/search-operator
kubectl -n platform-mesh-system logs deployment/search-service
kubectl -n platform-mesh-system get httproute search-service -o yaml
kubectl --kubeconfig search-provider-admin.kubeconfig get apiexportendpointslice search.platform-mesh.io -o yaml
kubectl --kubeconfig acme-admin.kubeconfig get apibinding search.platform-mesh.io -o yaml
~~~

| Problem | Check |
| --- | --- |
| Pods fail to start | Kubeconfig Secret key `kubeconfig`, kcp connectivity, endpoint slice endpoints, and OpenSearch URL/password/TLS. |
| No indices or documents | Bindings are `Bound`, claims are accepted, GVKs are configured, and AccountInfo exists. SearchIndex objects live in `root:orgs`; the resource plural is `searchindices`. |
| Authentication or empty results | Organization Host and Bearer header reach the service; TokenReview workspace accepts the JWT; OpenFGA store, user, account membership, and resource `get` permission match. |
| Route unavailable | DNS/TLS and HTTPRoute `Accepted`/`ResolvedRefs` conditions. The chart expects `k8sapi-gateway` in the application namespace. |

See the full [operator values](../charts/search-operator/values.yaml), [service values](../charts/search-service/values.yaml), and [authorization design](../adr/002-search-authorization.md) for other options.
