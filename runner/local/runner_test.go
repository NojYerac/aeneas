package local_test

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/sirupsen/logrus"

	"github.com/nojyerac/aeneas/domain"
	"github.com/nojyerac/aeneas/runner/local"
	"github.com/nojyerac/go-lib/log"
)

var _ = Describe("LocalRunner", func() {
	var (
		runner *local.LocalRunner
		logger logrus.FieldLogger
		ctx    context.Context
	)

	BeforeEach(func() {
		logger = log.NewLogger(log.TestConfig)

		var err error
		runner, err = local.NewLocalRunner(logger)
		Expect(err).NotTo(HaveOccurred())
		Expect(runner).NotTo(BeNil())

		ctx = context.Background()
	})

	AfterEach(func() {
		if runner != nil {
			_ = runner.Close()
		}
	})

	Describe("Execute", func() {
		Context("with a simple successful command", func() {
			It("should execute and return exit code 0", func() {
				step := &domain.StepDefinition{
					Name:           "test-echo",
					Image:          testImage,
					Command:        []string{"echo"},
					Args:           []string{"hello world"},
					Env:            nil,
					TimeoutSeconds: 30,
				}

				result := runner.Execute(ctx, step)
				Expect(result).NotTo(BeNil())
				Expect(result.Error).NotTo(HaveOccurred())
				Expect(result.ExitCode).To(Equal(0))
				Expect(result.Logs).To(ContainSubstring("hello world"))
			})
		})

		Context("with a failing command", func() {
			It("should return non-zero exit code", func() {
				step := &domain.StepDefinition{
					Name:           "test-fail",
					Image:          testImage,
					Command:        []string{shellCommand},
					Args:           []string{shellFlagC, "exit 42"},
					Env:            nil,
					TimeoutSeconds: 30,
				}

				result := runner.Execute(ctx, step)
				Expect(result).NotTo(BeNil())
				Expect(result.Error).NotTo(HaveOccurred())
				Expect(result.ExitCode).To(Equal(42))
			})
		})

		Context("when timeout is specified", func() {
			It("should timeout long-running commands", func() {
				Skip("Integration test - requires Docker daemon")

				step := &domain.StepDefinition{
					Name:           "test-timeout",
					Image:          testImage,
					Command:        []string{"sleep"},
					Args:           []string{"30"},
					TimeoutSeconds: 1,
				}

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				result := runner.Execute(ctx, step)
				Expect(result).NotTo(BeNil())
				Expect(result.Error).To(HaveOccurred())
			})
		})

		Context("when environment variables are provided", func() {
			It("should pass them to the container", func() {
				Skip("Integration test - requires Docker daemon")

				step := &domain.StepDefinition{
					Name:    "test-env",
					Image:   testImage,
					Command: []string{shellCommand},
					Args:    []string{shellFlagC, "echo $TEST_VAR"},
					Env: map[string]string{
						"TEST_VAR": "test_value",
					},
				}

				result := runner.Execute(ctx, step)
				Expect(result).ToNot(BeNil())
				Expect(result.Error).ToNot(HaveOccurred())
				Expect(result.Logs).To(ContainSubstring("test_value"))
			})
		})
	})

	Describe("NewLocalRunner", func() {
		Context("when Docker is available", func() {
			It("should create a new runner successfully", func() {
				Skip("Integration test - requires Docker daemon")

				r, err := local.NewLocalRunner(logger)
				Expect(err).ToNot(HaveOccurred())
				Expect(r).ToNot(BeNil())

				_ = r.Close()
			})
		})
	})
})
