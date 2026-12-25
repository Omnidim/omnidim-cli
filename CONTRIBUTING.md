# Contributing

You need the Go version named in `go.mod`, [golangci-lint](https://golangci-lint.run) and [shellcheck](https://www.shellcheck.net).

```bash
make build
make test
make lint
```

## Where things live

| Path | What it holds |
|---|---|
| `cmd/omnidim` | The program's entry point |
| `cmd/gen-catalog` | Turns the public `openapi.yaml` into the command catalog |
| `internal/catalog` | The generated catalog, built into the program |
| `internal/cli` | Commands, flags and output |
| `internal/api` | HTTP requests, retries and errors |
| `internal/validate` | Checks a request against its schema before it is sent |
| `internal/credentials` | Reads and saves the API key |
| `script/install.sh` | The installer |
| `docs/images` | Pictures for the README |

## Change a command

Commands, flags and help text come from the [API definition](https://docs.omnidim.io/openapi.yaml). Do not edit `internal/catalog/data`. When the definition changes, run `make generate`.

`login`, `logout`, `status`, `doctor`, `call`, `setup` and `commands` are written by hand in `internal/cli`.

## Open a pull request

Use a [conventional commit](https://www.conventionalcommits.org) title, such as `fix: keep the call id when waiting fails`. Release notes come from it. Everyone who takes part follows the [code of conduct](CODE_OF_CONDUCT.md).
