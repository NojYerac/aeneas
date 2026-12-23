package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/nojyerac/aeneas/engine"
	libdb "github.com/nojyerac/go-lib/db"
	"github.com/nojyerac/go-lib/health"
	"github.com/nojyerac/go-lib/log"
	"github.com/nojyerac/go-lib/tracing"
)

type fakeDatabase struct{ libdb.Database }

func (fakeDatabase) Open(context.Context) error { return nil }

// lateSpanServer ends a span some time after shutdown begins, as an in-flight
// request would.
type lateSpanServer struct{ tp trace.TracerProvider }

func (s lateSpanServer) Start(ctx context.Context) error {
	<-ctx.Done()
	time.Sleep(200 * time.Millisecond)
	_, span := s.tp.Tracer("test").Start(context.Background(), "late-span")
	span.End()
	return nil
}

type panickingHealth struct {
	healthpb.UnimplementedHealthServer
}

func (panickingHealth) Check(context.Context, *healthpb.HealthCheckRequest) (*healthpb.HealthCheckResponse, error) {
	panic("boom: secret detail")
}

// The go-lib gRPC logger can be set only once per process.
var (
	grpcOnce   sync.Once
	grpcServer *grpc.Server
	grpcHook   *logtest.Hook
)

func errorMessages(hook *logtest.Hook) []string {
	var messages []string
	for _, entry := range hook.AllEntries() {
		if entry.Level <= logrus.ErrorLevel {
			messages = append(messages, entry.Message)
		}
	}
	return messages
}

var _ = Describe("run", func() {
	var (
		logger *logrus.Logger
		hook   *logtest.Hook
		ctx    context.Context
		cancel context.CancelFunc
		done   chan struct{}
	)

	BeforeEach(func() {
		logger, hook = logtest.NewNullLogger()
		ctx, cancel = context.WithCancel(log.WithLogger(context.Background(), logger))
		done = make(chan struct{})
	})

	start := func(traceFile string) {
		tp, starter := tracing.NewTracerProvider(&tracing.Configuration{ExporterType: "file", FilePath: traceFile})
		hc := health.NewChecker(&health.Configuration{CheckInterval: time.Minute})
		eng := engine.New(nil, nil, nil, nil, engine.WithLogger(logger), engine.WithPollInterval(time.Hour))
		go func() {
			defer GinkgoRecover()
			defer close(done)
			run(ctx, fakeDatabase{}, hc, lateSpanServer{tp}, eng, starter)
		}()
	}

	It("exports spans that end while the other components stop", func() {
		traceFile := filepath.Join(GinkgoT().TempDir(), "trace.json")
		start(traceFile)
		Eventually(traceFile).Should(BeAnExistingFile())

		cancel()

		Eventually(done).Should(BeClosed())
		Expect(os.ReadFile(traceFile)).To(ContainSubstring("late-span"))
		Expect(errorMessages(hook)).To(BeEmpty())
	})

	It("logs a tracing failure and keeps running", func() {
		start(filepath.Join(GinkgoT().TempDir(), "missing", "trace.json"))

		Eventually(func() []string { return errorMessages(hook) }).Should(ContainElement("tracing exporter failed"))
		Consistently(done).ShouldNot(BeClosed())

		cancel()
		Eventually(done).Should(BeClosed())
	})
})

var _ = Describe("newGRPCServer", func() {
	It("logs a recovered panic and tells the client nothing about it", func() {
		grpcOnce.Do(func() {
			var logger *logrus.Logger
			logger, grpcHook = logtest.NewNullLogger()
			grpcServer = newGRPCServer(logger, func(s *grpc.Server) {
				healthpb.RegisterHealthServer(s, panickingHealth{})
			})
		})
		grpcHook.Reset()
		listener := bufconn.Listen(1024 * 1024)
		go func() { _ = grpcServer.Serve(listener) }()
		DeferCleanup(listener.Close)

		conn, err := grpc.NewClient("passthrough:///bufnet",
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
				return listener.DialContext(ctx)
			}),
		)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(conn.Close)

		_, err = healthpb.NewHealthClient(conn).Check(context.Background(), &healthpb.HealthCheckRequest{})

		Expect(status.Code(err)).To(Equal(codes.Internal))
		Expect(status.Convert(err).Message()).To(Equal("internal error"))
		Expect(errorMessages(grpcHook)).To(ContainElement("recovered from panic in gRPC server"))
	})
})
