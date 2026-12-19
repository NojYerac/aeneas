package local

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/nojyerac/aeneas/domain"
	"github.com/nojyerac/aeneas/runner"
	"github.com/sirupsen/logrus"
)

var _ runner.Runner = (*LocalRunner)(nil)

// LocalRunner executes workflow steps using Docker containers on the local machine
type LocalRunner struct {
	client *client.Client
	logger logrus.FieldLogger
}

// NewLocalRunner creates a new LocalRunner instance
func NewLocalRunner(logger logrus.FieldLogger) (*LocalRunner, error) {
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return nil, fmt.Errorf("failed to create docker client: %w", err)
	}

	return &LocalRunner{
		client: cli,
		logger: logger,
	}, nil
}

// Execute runs a workflow step in a Docker container
func (r *LocalRunner) Execute(ctx context.Context, step *domain.StepDefinition) *runner.Result {
	// Set timeout if specified
	if step.TimeoutSeconds > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(step.TimeoutSeconds)*time.Second)
		defer cancel()
	}

	// Pull image if not present
	if err := r.ensureImage(ctx, step.Image); err != nil {
		return &runner.Result{
			Error: fmt.Errorf("failed to ensure image %s: %w", step.Image, err),
		}
	}

	// Prepare container configuration
	config := &container.Config{
		Image: step.Image,
		Cmd:   append(step.Command, step.Args...),
		Env:   mapToEnvSlice(step.Env),
	}

	// Create container
	resp, err := r.client.ContainerCreate(ctx, client.ContainerCreateOptions{Config: config})
	if err != nil {
		return &runner.Result{
			Error: fmt.Errorf("failed to create container: %w", err),
		}
	}
	containerID := resp.ID

	// Ensure cleanup
	defer func() {
		removeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := r.client.ContainerRemove(removeCtx, containerID, client.ContainerRemoveOptions{Force: true})
		if err != nil {
			r.logger.WithError(err).WithField("container_id", containerID).Warn("Failed to remove container")
		}
	}()

	// Start container
	if _, err := r.client.ContainerStart(ctx, containerID, client.ContainerStartOptions{}); err != nil {
		return &runner.Result{
			Error: fmt.Errorf("failed to start container: %w", err),
		}
	}

	// Wait for container to finish
	waitRes := r.client.ContainerWait(ctx, containerID, client.ContainerWaitOptions{
		Condition: container.WaitConditionNotRunning,
	})
	select {
	case err := <-waitRes.Error:
		if err != nil {
			return &runner.Result{
				Error: fmt.Errorf("error waiting for container: %w", err),
			}
		}
	case status := <-waitRes.Result:
		// Get container logs
		logs, err := r.captureLogs(ctx, containerID)
		if err != nil {
			r.logger.WithError(err).Warn("failed to retrieve container logs")
			logs = fmt.Sprintf("(failed to retrieve logs: %v)", err)
		}

		return &runner.Result{
			ExitCode: int(status.StatusCode),
			Logs:     logs,
		}
	}

	return &runner.Result{
		Error: ctx.Err(),
	}
}

// ensureImage pulls the image if it's not already present locally
func (r *LocalRunner) ensureImage(ctx context.Context, imageName string) error {
	_, err := r.client.ImageInspect(ctx, imageName)
	if err == nil {
		// Image already exists
		return nil
	}

	r.logger.WithField("image", imageName).Info("Pulling image")
	reader, err := r.client.ImagePull(ctx, imageName, client.ImagePullOptions{})
	if err != nil {
		return err
	}
	defer reader.Close()

	// Consume the pull output to ensure it completes
	_, err = io.Copy(io.Discard, reader)
	return err
}

// captureLogs retrieves container logs (stdout + stderr combined)
func (r *LocalRunner) captureLogs(ctx context.Context, containerID string) (string, error) {
	logs, err := r.client.ContainerLogs(ctx, containerID, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
	})
	if err != nil {
		return "", err
	}
	defer logs.Close()

	return demuxLogs(logs)
}

// demuxLogs strips Docker's multiplexed stream framing (used for non-TTY
// containers) and returns the payload of stdout and stderr in arrival order.
func demuxLogs(src io.Reader) (string, error) {
	var out bytes.Buffer
	if _, err := stdcopy.StdCopy(&out, &out, src); err != nil {
		return "", fmt.Errorf("failed to demultiplex container logs: %w", err)
	}

	return out.String(), nil
}

// mapToEnvSlice converts a map of environment variables to a slice of KEY=VALUE strings
func mapToEnvSlice(env map[string]string) []string {
	if env == nil {
		return nil
	}

	envSlice := make([]string, 0, len(env))
	for k, v := range env {
		envSlice = append(envSlice, k+"="+v)
	}
	return envSlice
}

// Close releases resources held by the LocalRunner
func (r *LocalRunner) Close() error {
	if r.client != nil {
		return r.client.Close()
	}
	return nil
}
