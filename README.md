# Aeneas

**A Kubernetes-native workflow orchestration engine for multi-step job execution**

---

## Problem Statement

Modern CI/CD pipelines and data processing workflows need to orchestrate complex sequences of containerized tasks. Existing solutions like Argo Workflows and Tekton solve this well, but they introduce significant operational overhead for teams that need simple, reliable task orchestration without the complexity of full GitOps platforms.

**Aeneas** provides a lightweight, Kubernetes-native alternative: define workflows as sequences of container steps, execute them as Kubernetes Jobs, and track their lifecycle through a clean REST API.

---

## Why Build This?

This project demonstrates:

1. **Systems thinking** — Workflow orchestration is a well-understood domain with clear boundaries, making it ideal for showcasing clean architecture patterns
2. **Production-grade Go** — Modern Go service design with domain-driven structure, interface-based persistence, and comprehensive test coverage
3. **Kubernetes expertise** — Native integration with the Kubernetes API for job management and lifecycle tracking
4. **Engineering judgment** — Intentional scope management (MVP-focused) and honest documentation of tradeoffs

Rather than adding features to existing tools, Aeneas explores how to build a focused, maintainable orchestrator from first principles.

---

## Is Aeneas Right for You?

**TL;DR:** Aeneas is for small-to-medium teams orchestrating simple, Kubernetes-native workflows. If you need durable execution, multi-year workflows, or enterprise-scale orchestration, use Temporal, Argo, or Conductor instead.

👉 **Read the full comparison**: [Aeneas vs. Temporal vs. Argo vs. Conductor](docs/COMPARISON.md)

This document provides an honest assessment of when to use Aeneas (and when not to), including a feature matrix, architectural philosophy differences, and a decision framework to help you choose the right orchestrator for your use case.

---

## Architecture

Aeneas follows **hexagonal (ports & adapters) architecture** with a clean domain core:

```mermaid
graph TB
    subgraph "API Layer"
        HTTP[HTTP API<br/>REST endpoints]
        gRPC[gRPC API<br/>planned]
    end
    
    subgraph "Domain Layer"
        Engine[Execution Engine<br/>State machine & orchestration]
        Entities[Domain Entities<br/>Workflow, Execution, StepExecution]
        Repos[Repository Interfaces<br/>Persistence contracts]
    end
    
    subgraph "Infrastructure Layer"
        DB[(PostgreSQL<br/>Workflow & execution state)]
        K8s[Kubernetes API<br/>Job runner adapter]
    end
    
    HTTP --> Engine
    gRPC -.-> Engine
    Engine --> Entities
    Engine --> Repos
    Repos --> DB
    Engine -.-> K8s
    
    style Engine fill:#e1f5ff
    style Entities fill:#e1f5ff
    style K8s fill:#fff3cd
    style gRPC fill:#f0f0f0
```

**Key Components:**

- **Domain Layer**: Core business logic with enforced state transitions (`pending → running → succeeded/failed`)
- **Repositories**: Interface-based persistence adapters (PostgreSQL implementation complete)
- **Execution Engine**: *(planned)* Orchestrates step execution and state updates
- **Job Runner**: *(planned)* Kubernetes adapter to spawn and monitor Jobs

---

## Current Status

### ✅ Completed (Step 2: Domain Model and Persistence)

- **Domain entities** with full state machines for workflows, executions, and step executions
- **Repository interfaces** defining persistence contracts (`WorkflowRepository`, `ExecutionRepository`, `StepExecutionRepository`)
- **PostgreSQL implementation** with comprehensive test coverage (~1,500 lines of tested persistence logic)
- **State transition validation** ensuring workflows can only move through valid lifecycle states

### 🚧 In Progress

- **HTTP API** for workflow registration and execution triggers (Step 3)
- **Kubernetes Job runner adapter** (Step 4)
- **Execution engine** for step orchestration (Step 5)

### 📋 Planned

- gRPC API with protobuf-based service definitions
- Prometheus metrics for execution tracking
- Helm chart for production deployment
- RBAC manifests for least-privilege Kubernetes access

See [`plans/01-MVP-PLAN.md`](plans/01-MVP-PLAN.md) for the full roadmap.

---

## Design Decisions

### Why Clean Architecture?

Separating domain logic from infrastructure concerns makes the codebase:
- **Testable**: Domain logic can be verified without database/Kubernetes dependencies
- **Maintainable**: Clear boundaries prevent infrastructure details from leaking into business logic
- **Flexible**: Swap PostgreSQL for another datastore without touching the domain layer

### Why Domain-Driven Design?

Workflow orchestration has well-defined entities (workflows, executions, steps) and state machines. DDD patterns enforce correct state transitions at the model level, preventing invalid states at runtime.

### Why Go?

- **Kubernetes-native**: Official `client-go` library for first-class K8s integration
- **Operational simplicity**: Single static binary with no runtime dependencies
- **Performance**: Efficient for high-throughput execution tracking and state updates
- **Standard library**: Built-in HTTP server, context propagation, and testing framework

---

## Authentication and authorization

Aeneas does not authenticate its callers. To keep the microservices as small as possible, a single auth service checks credentials on each incoming request and adds a signed JWT before routing the request to the service that handles it.

This arrangement has three consequences:

- **Aeneas does not implement credential checking, user management or API keys.** Those concerns belong to the auth service.
- **Aeneas is meant to run behind the auth service and must not be exposed to clients directly.** The workflow API accepts the image, command, args and env for each step (see `transport/http/http.go` for the HTTP routes and `transport/rpc/rpc.go` for the gRPC services), and the Kubernetes runner (`runner/k8s/runner.go`) turns those steps into Kubernetes Jobs. Reachability should therefore be limited to the auth service, for example with a cluster-internal Service and a NetworkPolicy.
- **The signed JWT that the auth service adds is the contract between the auth service and Aeneas.**

The following parts of this design are not yet specified:

- How Aeneas consumes the JWT, including signature verification and claims-based authorization.
- The name and location of the auth service.
- How the signing key is distributed to the auth service and to Aeneas.

## Project Structure

```
aeneas/
├── api/                    # API contracts (protobuf, OpenAPI)
├── cmd/aeneas/             # Service entrypoint
├── config/                 # Configuration management
├── domain/                 # Core business logic
│   ├── entities.go         # Workflow, Execution, StepExecution
│   ├── repository.go       # Persistence interfaces
│   └── status.go           # State machines & transitions
├── db/                # PostgreSQL repository implementations
├── transport/              # HTTP & gRPC handlers (planned)
├── plans/                  # Architecture decision records
└── Makefile
```

---

## Running Locally

### Prerequisites

- Go 1.27.5+ (matches the `go` directive in go.mod)
- PostgreSQL 15+ (for persistence tests)
- Make

### Kubernetes compatibility

The Kubernetes job runner (`runner/k8s`) is built on `k8s.io/client-go` v0.38.0, with `k8s.io/api` and `k8s.io/apimachinery` at v0.38.0 (see `go.mod`).

The supported cluster versions for this client-go release are **unverified**. The [client-go compatibility matrix](https://github.com/kubernetes/client-go/blob/v0.38.0/README.md#compatibility-matrix) at tag `v0.38.0` has no row for v0.38.0. Its last numbered row is `v0.34.0` (exact match ✓ for Kubernetes 1.34). The matrix's `HEAD` row, which tracks the development branch and not a release, is marked partial (`+-`) for Kubernetes 1.29 through 1.34. Client-go `v0.x.y` tags match Kubernetes `v1.x.y` releases, so v0.38.0 corresponds to Kubernetes 1.38.0 code, but no cluster range is claimed for it. Until the matrix lists v0.38.0, do not assume a cluster range; test the runner against the cluster version you deploy to.

### Quick Start

```bash
# Install dependencies
go mod tidy

# Run tests (includes integration tests)
make test

# Run the service locally
make run
```

### Configuration

All configuration uses environment variables prefixed with `AENEAS_`:

| Variable | Default | Description |
|----------|---------|-------------|
| `AENEAS_PORT` | `8080` | HTTP server port |
| `AENEAS_LOG_LEVEL` | `info` | Logging verbosity (`debug`, `info`, `warn`, `error`) |
| `AENEAS_DB_HOST` | `localhost` | PostgreSQL host |
| `AENEAS_DB_PORT` | `5432` | PostgreSQL port |
| `AENEAS_DB_NAME` | `aeneas` | Database name |

---

## Testing Philosophy

The project maintains **high test coverage** with clear separation:

- **Unit tests**: Domain logic and state machine validation
- **Integration tests**: Repository implementations against real PostgreSQL
- **Test helpers**: Reusable fixtures for database setup/teardown

Run the full suite:

```bash
make test          # All tests
make test-unit     # Domain layer only
make test-int      # Persistence layer
```

---

## Roadmap

- [ ] Complete HTTP API (Step 3)
- [ ] Implement Kubernetes Job runner (Step 4)
- [ ] Build execution engine with step orchestration (Step 5)
- [ ] Add observability (metrics, structured logging) (Step 6)
- [ ] Publish Helm chart and deployment guide (Step 7)
- [ ] Tag `v0.1.0` MVP release (Step 8)

---

## Context

This project was built as a portfolio demonstration of:
- Clean architecture in Go
- Domain-driven design for state-heavy systems
- Test-driven development with high coverage
- Kubernetes-native service design

It intentionally stays focused on **workflow orchestration** rather than expanding into adjacent concerns (secret management, artifact storage, etc.). Scope discipline is a feature.

---

## License

MIT
