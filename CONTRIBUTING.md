# Contributing to Dock

For bugs, include the commit or release, architecture, Linux or WSL2 version,
runtime, steps to reproduce and expected result. Redact private paths and
credentials. Report security issues [privately](SECURITY.md).

## Runtime

Use Go 1.26 or newer on Linux. Keep changes focused, add tests for changed
behavior and run these checks from the repository root.

```sh
gofmt -l cmd internal
go vet ./...
go test ./...
go build ./...
```

The formatter should print no files. For changes to startup, networking or
storage, run the relevant [smoke tests](README.md#development) on a dedicated
test machine. In your pull request, list the checks you ran and the runtime
you tested.
