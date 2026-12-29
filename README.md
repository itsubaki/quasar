[![PkgGoDev](https://pkg.go.dev/badge/github.com/itsubaki/quasar)](https://pkg.go.dev/github.com/itsubaki/quasar)
[![deploy](https://github.com/itsubaki/quasar/workflows/deploy/badge.svg)](https://github.com/itsubaki/quasar/actions)

# quasar

A quantum computing simulator as a Service.

## Deploying to Google Cloud Run

```shell
export PROJECT_ID=YOUR_GOOGLE_CLOUD_PROJECT_ID
export LOCATION=YOUR_GOOGLE_CLOUD_LOCATION
export IMAGE=${LOCATION}-docker.pkg.dev/${PROJECT_ID}/quasar/app

gcloud builds submit --config cloudbuild.yaml --substitutions=_IMAGE=${IMAGE},_TAG=latest .
gcloud run deploy --image ${IMAGE} --set-env-vars=PROJECT_ID=${PROJECT_ID} quasar
```

## Examples

```qasm
% cat testdata/bell.qasm
OPENQASM 3.0;
include "stdgates.inc";

qubit[2] q;
reset q;

h q[0];
cx q[0], q[1];
```

```shell
curl -s \
    $(gcloud run services describe quasar --project ${PROJECT_ID} --format 'value(status.url)')/quasar.v1.QuasarService/Simulate \
    -H "Authorization: Bearer $(gcloud auth print-identity-token)" \
    -H "Content-Type: application/json" \
    -d "$(jq -Rs '{code: .}' testdata/bell.qasm)" | jq
```

```json
{
  "states": [
    {
      "probability": 0.5,
      "amplitude": {
        "real": 0.7071,
        "imag": 0
      },
      "binary_string": [
        "00"
      ]
    },
    {
      "probability": 0.5,
      "amplitude": {
        "real": 0.7071,
        "imag": 0
      },
      "binary_string": [
        "11"
      ]
    }
  ]
}
```

## CLI

```shell
go install github.com/itsubaki/quasar/cli/quasar@latest
```

```
% quasar --help
NAME:
   quasar - Quasar CLI

USAGE:
   quasar [global options] [command [command options]]

COMMANDS:
   format    Format OpenQASM code
   validate  Validate OpenQASM code
   simulate  Simulate OpenQASM code
   share     Share OpenQASM code
   edit      Edit a shared snippet
   help, h   Shows a list of commands or help for one command

GLOBAL OPTIONS:
   --target-url string      URL of the target Google Cloud Run service [$TARGET_URL]
   --identity-token string  Identity token for authenticating with Cloud Run [$IDENTITY_TOKEN]
   --help, -h               show help
```

## MCP(Model Context Protocol)

Quasar exposes a stateless MCP server over Streamable HTTP at `/mcp`.

```shell
echo "$(gcloud run services describe quasar --project ${PROJECT_ID} --format 'value(status.url)')/mcp"
```

### Codex

For a publicly accessible Cloud Run service:

```shell
codex mcp add quasar --url "$(gcloud run services describe quasar --project ${PROJECT_ID} --format 'value(status.url)')/mcp"
```

For an authenticated Cloud Run service, configure `~/.codex/config.toml` with a header helper:

```toml
[mcp_servers.quasar]
url = "https://<quasar-host>/mcp"
http_headers_helper = '''
gcloud auth print-identity-token | jq -R '{Authorization: ("Bearer " + .)}'
'''
```

Codex obtains the identity token through `gcloud` and refreshes the headers when a same-origin POST returns HTTP 401 or 403. It retries the request once if the headers have changed.
