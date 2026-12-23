package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"go.opentelemetry.io/otel/trace"

	"github.com/nojyerac/aeneas/engine"
	libdb "github.com/nojyerac/go-lib/db"
	"github.com/nojyerac/go-lib/health"
	"github.com/nojyerac/go-lib/log"
	"github.com/nojyerac/go-lib/tracing"
)

type fakeDatabase struct{ libdb.Database }

func (fakeDatabase) Open(context.Context) error { return nil }

type idleServer struct{}

func (idleServer) Start(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

// slowFlushStarter takes a while to return once canceled, like a slow flush.
type slowFlushStarter struct{ flushed atomic.Bool }

func (s *slowFlushStarter) Start(ctx context.Context) error {
	<-ctx.Done()
	time.Sleep(200 * time.Millisecond)
	s.flushed.Store(true)
	return ctx.Err()
}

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

	start := func(starter tracing.Starter) {
		hc := health.NewChecker(&health.Configuration{CheckInterval: time.Minute})
		eng := engine.New(nil, nil, nil, nil, engine.WithLogger(logger), engine.WithPollInterval(time.Hour))
		go func() {
			defer GinkgoRecover()
			defer close(done)
			run(ctx, fakeDatabase{}, hc, idleServer{}, eng, starter)
		}()
	}

	fileTracing := func(traceFile string) (trace.TracerProvider, tracing.Starter) {
		return tracing.NewTracerProvider(&tracing.Configuration{ExporterType: "file", FilePath: traceFile})
	}

	It("exports spans ended before the cancel and shuts the provider down", func() {
		traceFile := filepath.Join(GinkgoT().TempDir(), "trace.json")
		tp, starter := fileTracing(traceFile)
		start(starter)
		// A span that ends before the exporter has started is dropped, so retry.
		Eventually(func() ([]byte, error) {
			_, span := tp.Tracer("test").Start(context.Background(), "early-span")
			span.End()
			return os.ReadFile(traceFile)
		}).Should(ContainSubstring("early-span"))

		cancel()

		Eventually(done).Should(BeClosed())
		_, span := tp.Tracer("test").Start(context.Background(), "after-shutdown")
		Expect(span.IsRecording()).To(BeFalse())
		Expect(errorMessages(hook)).To(BeEmpty())
	})

	It("does not return before tracing has stopped", func() {
		starter := &slowFlushStarter{}
		start(starter)

		cancel()

		Eventually(done).Should(BeClosed())
		Expect(starter.flushed.Load()).To(BeTrue())
	})

	It("logs a tracing failure and keeps running", func() {
		_, starter := fileTracing(filepath.Join(GinkgoT().TempDir(), "missing", "trace.json"))
		start(starter)

		Eventually(func() []string { return errorMessages(hook) }).Should(ContainElement("tracing exporter failed"))
		Consistently(done).ShouldNot(BeClosed())

		cancel()
		Eventually(done).Should(BeClosed())
	})
})
