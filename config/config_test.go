package config_test

import (
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"

	"github.com/nojyerac/aeneas/config"
	"github.com/nojyerac/go-lib/version"
)

var _ = Describe("InitAndValidate", func() {
	BeforeEach(func() {
		// The loader adds flags to the global flag set and parses os.Args, which
		// holds the go test flags here.
		args, flags := os.Args, pflag.CommandLine
		os.Args = args[:1]
		pflag.CommandLine = pflag.NewFlagSet(args[0], pflag.ContinueOnError)
		DeferCleanup(func() {
			os.Args, pflag.CommandLine = args, flags
		})

		version.SetServiceName("aeneas")
		t := GinkgoT()
		// The default, ./config, is relative to the working directory.
		t.Setenv("AENEAS_CONFIG_DIR", t.TempDir())
		t.Setenv("AENEAS_NO_TLS", "true")
		t.Setenv("AENEAS_DATABASE_CONNECTION_STRING", "postgres://localhost/aeneas")
		t.Setenv("AENEAS_HEALTHCHECK_CHECK_INTERVAL", "30s")
	})

	DescribeTable("loads the configuration for each tracing exporter",
		func(exporterType, otlpEndpoint string) {
			t := GinkgoT()
			t.Setenv("AENEAS_EXPORTER_TYPE", exporterType)
			t.Setenv("AENEAS_FILE_PATH", "trace.json")
			t.Setenv("AENEAS_OTLP_ENDPOINT", otlpEndpoint)

			Expect(config.InitAndValidate()).To(Succeed())
			Expect(config.TraceConfig.ExporterType).To(Equal(exporterType))
			Expect(config.TraceConfig.OtlpEndpoint).To(Equal(otlpEndpoint))
		},
		Entry("noop", "noop", ""),
		Entry("stdout", "stdout", ""),
		Entry("file", "file", ""),
		Entry("otlp_http", "otlp_http", "localhost:4318"),
		Entry("otlp_grpc", "otlp_grpc", "localhost:4317"),
	)
})
