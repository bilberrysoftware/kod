# Multi-Helmfile example

A minimal root Helmfile with a local sub-Helmfile and chart, used by the S05
Helmfile sub-Helmfile and selector tests. Package it with:

```sh
kod package -c examples/helmfile-multifile/helmfile.yaml --oci=false
# Or restrict releases by label:
kod package -c examples/helmfile-multifile/helmfile.yaml --oci=false --selector tier=demo
```

The sub-Helmfile path is local and relative; remote Helmfile sources are not supported.
