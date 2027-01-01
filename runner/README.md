# Runner Package

The `runner` package provides interfaces and implementations for executing workflow steps.

## Components

### Runner Interface (`runner/runner.go`)

The core `Runner` interface defines how workflow steps are executed:

```go
type Runner interface {
    Execute(ctx context.Context, step *domain.StepDefinition) *Result
}
```

`Execute` takes a pointer to the step and returns a single `*Result`. Failures are reported in `Result.Error`; there is no separate `error` return value.

#### Result Structure

```go
type Result struct {
    ExitCode int
    Error    error
    Logs     string
}
```

### Mock Runner (`mocks/runner/`)

`mocks/runner/mock_Runner.go` is a mockery-generated mock (mockery v2.53.6) of `Runner`. Import it as `github.com/nojyerac/aeneas/mocks/runner` and set expectations with `EXPECT()`:

```go
import (
    "github.com/nojyerac/aeneas/runner"
    mockrunner "github.com/nojyerac/aeneas/mocks/runner"
    "github.com/stretchr/testify/mock"
)

m := mockrunner.NewMockRunner(t)
m.EXPECT().
    Execute(mock.Anything, mock.Anything).
    Return(&runner.Result{ExitCode: 0, Logs: "build successful"})
```

### LocalRunner (`runner/local/`)

Docker-based implementation that executes steps in containers:

- **Purpose**: Production execution of workflow steps on local machines
- **Requirements**:
  - Docker daemon running and accessible (connection settings come from the environment via `client.FromEnv`, e.g. `DOCKER_HOST`)
  - Docker SDK for Go (`github.com/moby/moby/client`, `github.com/moby/moby/api`)
  - Go 1.27.5+ (matches go.mod)

#### LocalRunner Features

- Automatic image pulling if not present locally
- Container lifecycle management (create, start, wait, cleanup)
- Timeout support via `TimeoutSeconds` (applied as a context deadline)
- Log capture (stdout + stderr)
- Container removal on error paths

#### LocalRunner Example

```go
runner, err := local.NewLocalRunner(logger)
if err != nil {
    log.Fatal(err)
}
defer runner.Close()

step := &domain.StepDefinition{
    Name:           "build",
    Image:          "golang:1.27.5",
    Command:        []string{"go"},
    Args:           []string{"build", "./..."},
    Env:            map[string]string{"CGO_ENABLED": "0"},
    TimeoutSeconds: 300,
}

result := runner.Execute(ctx, step)
if result.Error != nil {
    log.Fatal(result.Error)
}
```

### K8sRunner (`runner/k8s/`)

Kubernetes-based implementation that executes steps as Kubernetes Jobs:

- **Purpose**: Production execution of workflow steps in Kubernetes clusters
- **Requirements**:
  - Access to a Kubernetes cluster (in-cluster or via kubeconfig)
  - Kubernetes client-go libraries
  - Proper RBAC permissions to create/manage Jobs and Pods
  - Go 1.27.5+ (matches go.mod)

#### K8sRunner Features

- Kubernetes Job creation from StepDefinitions
- DNS-compliant job naming (max 63 chars)
- Environment variable passing
- Timeout support via ActiveDeadlineSeconds
- Automatic Job cleanup via TTLSecondsAfterFinished
- Pod log capture
- Container exit code retrieval
- Support for both in-cluster and out-of-cluster configurations
- Configurable namespace (default: "aeneas")

#### K8sRunner Example

```go
runner, err := k8s.NewK8sRunner(k8s.Config{
    Namespace:               "aeneas",
    Kubeconfig:              "",     // empty = in-cluster config
    CleanupRetentionSeconds: 300,
}, logger)
if err != nil {
    log.Fatal(err)
}

step := &domain.StepDefinition{
    Name:           "build",
    Image:          "golang:1.27.5",
    Command:        []string{"go"},
    Args:           []string{"build", "./..."},
    Env:            map[string]string{"CGO_ENABLED": "0"},
    TimeoutSeconds: 300,
}

result := runner.Execute(ctx, step)
if result.Error != nil {
    log.Fatal(result.Error)
}
```

See [runner/k8s/README.md](k8s/README.md) for detailed usage and integration testing instructions.

## Testing

### LocalRunner Tests

The LocalRunner specs have no build tag. They run with the rest of the suite:

```bash
ginkgo -v runner/local/
```

The two container specs (successful and failing commands) need a reachable Docker daemon and network access to pull `alpine:latest`. The three specs that verify timeouts, environment variables and `NewLocalRunner` are skipped (`Skip(...)`), so they never run. The two demux specs (`demux_test.go`) need neither Docker nor network.

### Unit Tests (K8sRunner)

```bash
ginkgo -v runner/k8s/
```

The K8sRunner unit tests use a fake Kubernetes clientset and verify:
- Configuration handling (namespace, kubeconfig, cleanup retention)
- Defaults applied when namespace or cleanup retention is empty or zero
- StepDefinition handling
- Watch handling when the watch channel closes (`runner_watch_test.go`)

**Note**: Full integration tests for K8sRunner require a live Kubernetes cluster. See [runner/k8s/README.md](k8s/README.md) for manual integration test procedures using minikube or kind.

## Dependencies

### Common
- `github.com/sirupsen/logrus`: Logging
- `github.com/onsi/ginkgo/v2`: Test framework
- `github.com/onsi/gomega`: Test matchers

### LocalRunner
- `github.com/moby/moby/client` (v0.6.4) and `github.com/moby/moby/api` (v1.57.1): Docker SDK for container operations

### K8sRunner
- `k8s.io/client-go` (v0.38.0): Kubernetes client library
- `k8s.io/api` (v0.38.0): Kubernetes API types
- `k8s.io/apimachinery` (v0.38.0): Kubernetes API machinery

## Known Issues / Notes

1. **Go Toolchain**: `go.mod` declares `go 1.27.5`. With `GOTOOLCHAIN=auto` (the default since Go 1.21), an older Go command downloads that toolchain automatically.

2. **Integration Test Environment**: LocalRunner tests require a properly configured Docker environment. Consider using Docker-in-Docker or ensuring the test runner has Docker socket access.
