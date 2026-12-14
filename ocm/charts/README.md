# Per-chart OCM settings

`hack/release/build-aggregate.sh` publishes an OCM component for every chart
under `charts/`. All of them carry the version `V` of the build. The default
shape is

```
github.com/platform-mesh/contrib-search/<chart>:V       service component
  ├─ chart → github.com/platform-mesh/contrib-search/helm-charts/<chart>:V
  │            resource "chart" (the packaged chart in the OCI registry)
  │            source   "chart" (this repository at the released commit)
  └─ image → github.com/platform-mesh/contrib-search/images/<chart>:<image version>
```

A file `ocm/charts/<chart>.yaml` adjusts the shape for one chart. All keys are
optional:

| Key | Effect |
|---|---|
| `publish: false` | push the chart to the registry, but create no OCM component (library charts) |
| `flat: true` | put the chart resource directly into the service component, no `helm-charts/` layer |
| `image: false` | no `image` reference even though `appVersion` is set |
| `images:` | list of OCM resources (third-party images the chart deploys) |
| `extraReferences:` | additional `componentReferences` of the service component |

Charts without such a file use the defaults.

Search uses `flat: true` for both `search-operator` and `search-service`, so
each component exposes the `chart` resource that a ManagedProvider deploys
by default. The aggregate `github.com/platform-mesh/contrib-search:V` references
both components. Their image components retain the digest-pinned image and SBOMs.
Before packaging, the publisher sets each staged chart's `image.name` and
`image.tag` from its published image component, including the digest.

Push a `v<version>` tag to publish images, charts and the OCM aggregate to
`ghcr.io/<owner>/contrib-search`. Alternatively, run the `release` workflow with
a version; the shared publisher workflow creates the tag and triggers the same
pipeline. Manual releases require the `PM_PUBLISHER_PRIVATE_KEY` repository
secret, as in contrib-eventing. The `prerelease` workflow publishes the same
component structure with a generated development version. OCM signing remains
optional through `OCM_SIGNING_ENABLED`, `OCM_SIGNING_PRIVATE_KEY` and
`OCM_SIGNING_CERT`.
