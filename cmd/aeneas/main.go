package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/nojyerac/aeneas/config"
	"github.com/nojyerac/aeneas/db"
	"github.com/nojyerac/aeneas/engine"
	"github.com/nojyerac/aeneas/runner/local"
	"github.com/nojyerac/aeneas/service"
	"github.com/nojyerac/aeneas/transport/http"
	"github.com/nojyerac/aeneas/transport/rpc"
	libdb "github.com/nojyerac/go-lib/db"
	"github.com/nojyerac/go-lib/health"
	"github.com/nojyerac/go-lib/log"
	"github.com/nojyerac/go-lib/metrics"
	"github.com/nojyerac/go-lib/tracing"
	"github.com/nojyerac/go-lib/transport"
	libgrpc "github.com/nojyerac/go-lib/transport/grpc"
	libhttp "github.com/nojyerac/go-lib/transport/http"
	"github.com/nojyerac/go-lib/version"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
)

func main() {
	// init & config
	version.SetServiceName("aeneas")
	// SIGTERM is what container runtimes send; without it no spans are flushed there.
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := config.InitAndValidate(); err != nil {
		panic(err)
	}

	// telemetry
	logger := log.NewLogger(config.LogConfig)
	ctx = log.WithLogger(ctx, logger)
	tp, traceStarter := tracing.NewTracerProvider(config.TraceConfig)
	tracing.SetGlobal(tp)
	mp, metricHandler, err := metrics.NewMetricProvider()
	if err != nil {
		logger.WithError(err).Panic("failed to create metric provider")
	}
	metrics.SetGlobal(mp)
	hc := health.NewChecker(config.HealthConfig)

	// database
	database := libdb.NewDatabase(
		config.DBConfig,
		libdb.WithHealthChecker(hc),
		libdb.WithLogger(logger),
	)

	// repositories
	workflowRepo := db.NewWorkflowRepository(database, db.WithLogger(logger))
	executionRepo := db.NewExecutionRepository(database, db.WithLogger(logger))
	stepExecutionRepo := db.NewStepExecutionRepository(database, db.WithLogger(logger))

	// services
	workflowSvc := service.NewWorkflowService(workflowRepo)
	executionSvc := service.NewExecutionService(workflowRepo, executionRepo, stepExecutionRepo)
	runnr, err := local.NewLocalRunner(logger)
	if err != nil {
		logger.WithError(err).Panic("failed to create local runner")
	}
	eng := engine.New(workflowRepo, executionRepo, stepExecutionRepo, runnr, engine.WithLogger(logger))

	// transports
	hSrv := libhttp.NewServer(
		config.HTTPConfig,
		libhttp.WithMetricsHandler(metricHandler),
		libhttp.WithHealthChecker(hc),
	)
	http.RegisterRoutes(hSrv, workflowSvc, executionSvc)

	reg := rpc.RegisterServices(workflowSvc, executionSvc, rpc.WithLogger(logger))
	gSrv := newGRPCServer(logger, reg)

	srv, err := transport.NewServer(
		config.TransConfig,
		transport.WithHTTP(hSrv),
		transport.WithGRPC(gSrv),
	)
	if err != nil {
		logger.WithError(err).Panic("failed to create server")
	}
	// start everything
	run(ctx, database, hc, srv, eng, traceStarter)
}

// newGRPCServer builds the gRPC server. go-lib logs a recovered panic only to
// the logger set here, so without it a panic leaves no record.
func newGRPCServer(logger logrus.FieldLogger, register func(*grpc.Server)) *grpc.Server {
	libgrpc.SetLogger(logger)
	return libgrpc.NewServer(register)
}

func run(
	ctx context.Context,
	database libdb.Database,
	hc health.Checker,
	srv transport.Server,
	eng *engine.Engine,
	traceStarter tracing.Starter,
) {
	logger := log.FromContext(ctx)

	// Tracing stops on its own context, canceled only after the other components
	// have returned, so the spans they end while stopping are still exported.
	traceCtx, stopTracing := context.WithCancel(context.WithoutCancel(ctx))
	defer stopTracing()
	traceDone := make(chan struct{})
	go func() {
		defer close(traceDone)
		// Start blocks until canceled, then flushes spans and closes the exporter.
		if err := traceStarter.Start(traceCtx); err != nil && !errors.Is(err, context.Canceled) {
			logger.WithError(err).Error("tracing exporter failed")
		}
	}()

	wg := &sync.WaitGroup{}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := database.Open(ctx); err != nil {
			logger.WithError(err).Panic("database error")
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := srv.Start(ctx); err != nil && err != net.ErrClosed {
			logger.WithError(err).Panic("server error")
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := hc.Start(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.WithError(err).Panic("health checker error")
		}
	}()
	if err := eng.Start(ctx); err != nil && err != context.Canceled {
		logger.WithError(err).Panic("engine error")
	}

	logger.Info("Service starting")
	<-ctx.Done()
	_ = eng.Stop()
	logger.Info("Service stopping")
	wg.Wait()
	stopTracing()
	<-traceDone
	logger.Info("Service stopped")
}
