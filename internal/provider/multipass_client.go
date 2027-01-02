package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/sh05/terraform-provider-multipass/internal/common"
)

// ErrInstanceNotFound is returned when a requested Multipass instance does not exist.
var ErrInstanceNotFound = errors.New("instance not found")

// CommandRunner executes a CLI command with optional stdin and returns its stdout, stderr, and error.
type CommandRunner func(ctx context.Context, stdin io.Reader, name string, args ...string) (stdout []byte, stderr []byte, err error)

func defaultCommandRunner(ctx context.Context, stdin io.Reader, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// MultipassClient wraps the Multipass CLI.
type MultipassClient struct {
	binaryPath string
	runner     CommandRunner
}

// NewMultipassClient creates a new Multipass client using os/exec.
func NewMultipassClient(binaryPath string) *MultipassClient {
	return NewMultipassClientWithRunner(binaryPath, defaultCommandRunner)
}

// NewMultipassClientWithRunner creates a new Multipass client with a custom CommandRunner.
func NewMultipassClientWithRunner(binaryPath string, runner CommandRunner) *MultipassClient {
	if binaryPath == "" {
		binaryPath = "multipass"
	}
	if runner == nil {
		runner = defaultCommandRunner
	}
	return &MultipassClient{
		binaryPath: binaryPath,
		runner:     runner,
	}
}

func formatCommandOutput(stdout, stderr []byte) string {
	errStr := strings.TrimSpace(string(stderr))
	outStr := strings.TrimSpace(string(stdout))
	switch {
	case errStr != "" && outStr != "":
		return fmt.Sprintf("stderr: %s, stdout: %s", errStr, outStr)
	case errStr != "":
		return errStr
	default:
		return outStr
	}
}

func isNotFoundText(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "does not exist") || strings.Contains(lower, "not found")
}

// Launch creates a new Multipass instance.
func (c *MultipassClient) Launch(ctx context.Context, opts *common.LaunchOptions) error {
	if opts.CloudInit != "" && opts.CloudInitContent != "" {
		return fmt.Errorf("cloud_init and cloud_init_content cannot both be specified")
	}

	args := []string{"launch"}

	if opts.Image != "" {
		args = append(args, opts.Image)
	}

	if opts.Name != "" {
		args = append(args, "--name", opts.Name)
	}

	if opts.CPU != "" {
		args = append(args, "--cpus", opts.CPU)
	}

	if opts.Memory != "" {
		args = append(args, "--memory", opts.Memory)
	}

	if opts.Disk != "" {
		args = append(args, "--disk", opts.Disk)
	}

	var stdin io.Reader
	if opts.CloudInit != "" {
		args = append(args, "--cloud-init", opts.CloudInit)
	} else if opts.CloudInitContent != "" {
		args = append(args, "--cloud-init", "-")
		stdin = strings.NewReader(opts.CloudInitContent)
	}

	if opts.Bridged {
		args = append(args, "--bridged")
	}

	for _, n := range opts.Networks {
		parts := []string{"name=" + n.Name}
		if n.Mode != "" {
			parts = append(parts, "mode="+n.Mode)
		}
		if n.MAC != "" {
			parts = append(parts, "mac="+n.MAC)
		}
		args = append(args, "--network", strings.Join(parts, ","))
	}

	if opts.Timeout != "" {
		timeoutSeconds, err := c.durationToSeconds(opts.Timeout)
		if err != nil {
			return fmt.Errorf("invalid timeout format '%s': %w", opts.Timeout, err)
		}
		args = append(args, "--timeout", timeoutSeconds)
	}

	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, stdin, c.binaryPath, args...)
	if err != nil {
		return fmt.Errorf("failed to launch instance: %w, output: %s", err, formatCommandOutput(stdout, stderr))
	}

	return nil
}

// durationToSeconds converts positive duration strings like "5m", "300s", "10m30s" to integer seconds.
func (c *MultipassClient) durationToSeconds(durationStr string) (string, error) {
	duration, err := time.ParseDuration(durationStr)
	if err != nil {
		return "", err
	}
	if duration <= 0 {
		return "", fmt.Errorf("timeout duration must be positive, got %s", durationStr)
	}
	return strconv.FormatInt(int64(math.Ceil(duration.Seconds())), 10), nil
}

// GetInstance retrieves information about a specific instance.
func (c *MultipassClient) GetInstance(ctx context.Context, name string) (*common.MultipassInstance, error) {
	if name == "" {
		return nil, fmt.Errorf("instance name cannot be empty")
	}

	args := []string{"info", name, "--format", "json"}
	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		errOut := formatCommandOutput(stdout, stderr)
		if isNotFoundText(string(stderr)) {
			return nil, fmt.Errorf("%w: %s (%s)", ErrInstanceNotFound, name, strings.TrimSpace(string(stderr)))
		}
		if errOut != "" {
			return nil, fmt.Errorf("failed to get instance info: %w, output: %s", err, errOut)
		}
		return nil, fmt.Errorf("failed to get instance info: %w", err)
	}

	var info common.MultipassInstanceInfo
	if err := json.Unmarshal(stdout, &info); err != nil {
		return nil, fmt.Errorf("failed to parse instance info: %w", err)
	}

	if len(info.Errors) > 0 {
		joined := strings.Join(info.Errors, ", ")
		if isNotFoundText(joined) {
			return nil, fmt.Errorf("%w: %s (%s)", ErrInstanceNotFound, name, joined)
		}
		return nil, fmt.Errorf("multipass errors: %s", joined)
	}

	if instance, exists := info.Info[name]; exists {
		if instance.Name == "" {
			instance.Name = name
		}
		return &instance, nil
	}

	return nil, fmt.Errorf("%w: %s", ErrInstanceNotFound, name)
}

// ListInstances returns all instances.
func (c *MultipassClient) ListInstances(ctx context.Context) ([]common.MultipassInstance, error) {
	args := []string{"list", "--format", "json"}
	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		errOut := formatCommandOutput(stdout, stderr)
		if errOut != "" {
			return nil, fmt.Errorf("failed to list instances: %w, output: %s", err, errOut)
		}
		return nil, fmt.Errorf("failed to list instances: %w", err)
	}

	var instanceList common.MultipassInstanceList
	if err := json.Unmarshal(stdout, &instanceList); err != nil {
		return nil, fmt.Errorf("failed to parse instance list: %w", err)
	}

	if instanceList.List == nil {
		return []common.MultipassInstance{}, nil
	}

	return instanceList.List, nil
}

// DeleteInstance deletes a Multipass instance.
// When purge is true, it passes --purge scoped strictly to the target instance.
func (c *MultipassClient) DeleteInstance(ctx context.Context, name string, purge bool) error {
	args := []string{"delete"}
	if purge {
		args = append(args, "--purge")
	}
	args = append(args, name)

	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		if isNotFoundText(string(stderr)) {
			return fmt.Errorf("%w: %s (%s)", ErrInstanceNotFound, name, strings.TrimSpace(string(stderr)))
		}
		return fmt.Errorf("failed to delete instance: %w, output: %s", err, formatCommandOutput(stdout, stderr))
	}

	return nil
}

// StartInstance starts a stopped instance.
func (c *MultipassClient) StartInstance(ctx context.Context, name string) error {
	args := []string{"start", name}
	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		return fmt.Errorf("failed to start instance: %w, output: %s", err, formatCommandOutput(stdout, stderr))
	}

	return nil
}

// StopInstance stops a running instance.
func (c *MultipassClient) StopInstance(ctx context.Context, name string) error {
	args := []string{"stop", name}
	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		return fmt.Errorf("failed to stop instance: %w, output: %s", err, formatCommandOutput(stdout, stderr))
	}

	return nil
}

// SuspendInstance suspends a running instance.
func (c *MultipassClient) SuspendInstance(ctx context.Context, name string) error {
	args := []string{"suspend", name}
	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		return fmt.Errorf("failed to suspend instance: %w, output: %s", err, formatCommandOutput(stdout, stderr))
	}

	return nil
}

// RestartInstance restarts an instance.
func (c *MultipassClient) RestartInstance(ctx context.Context, name string) error {
	args := []string{"restart", name}
	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		return fmt.Errorf("failed to restart instance: %w, output: %s", err, formatCommandOutput(stdout, stderr))
	}

	return nil
}

// MountInstance mounts a local directory into a Multipass instance.
func (c *MultipassClient) MountInstance(ctx context.Context, instanceName string, opts common.MountOptions) error {
	args := []string{"mount"}

	if opts.Type != "" {
		args = append(args, "--type", opts.Type)
	}
	for _, u := range opts.UIDMaps {
		args = append(args, "--uid-map", u)
	}
	for _, g := range opts.GIDMaps {
		args = append(args, "--gid-map", g)
	}

	args = append(args, opts.Source, fmt.Sprintf("%s:%s", instanceName, opts.Target))

	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		return fmt.Errorf("failed to mount %s at %s:%s: %w, output: %s", opts.Source, instanceName, opts.Target, err, formatCommandOutput(stdout, stderr))
	}

	return nil
}

// UnmountInstance unmounts a directory from a Multipass instance.
func (c *MultipassClient) UnmountInstance(ctx context.Context, instanceName, target string) error {
	args := []string{"umount", fmt.Sprintf("%s:%s", instanceName, target)}

	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		return fmt.Errorf("failed to unmount %s:%s: %w, output: %s", instanceName, target, err, formatCommandOutput(stdout, stderr))
	}

	return nil
}

// ListNetworks returns host network devices available to Multipass instances.
func (c *MultipassClient) ListNetworks(ctx context.Context) ([]common.MultipassNetwork, error) {
	args := []string{"networks", "--format", "json"}
	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		errOut := formatCommandOutput(stdout, stderr)
		if errOut != "" {
			return nil, fmt.Errorf("failed to list networks: %w, output: %s", err, errOut)
		}
		return nil, fmt.Errorf("failed to list networks: %w", err)
	}

	var networkList common.MultipassNetworkList
	if err := json.Unmarshal(stdout, &networkList); err != nil {
		return nil, fmt.Errorf("failed to parse networks list: %w", err)
	}

	if networkList.List == nil {
		return []common.MultipassNetwork{}, nil
	}

	return networkList.List, nil
}

// GetInstanceConfig reads a "local.<name>.<key>" setting such as cpus, memory, or disk.
func (c *MultipassClient) GetInstanceConfig(ctx context.Context, name, key string) (string, error) {
	args := []string{"get", fmt.Sprintf("local.%s.%s", name, key)}
	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		return "", fmt.Errorf("failed to get %s for instance %s: %w, output: %s", key, name, err, formatCommandOutput(stdout, stderr))
	}

	return strings.TrimSpace(string(stdout)), nil
}

// SetInstanceConfig updates a stopped instance setting via `multipass set local.<name>.<key>=<value>`.
func (c *MultipassClient) SetInstanceConfig(ctx context.Context, name, key, value string) error {
	args := []string{"set", fmt.Sprintf("local.%s.%s=%s", name, key, value)}
	tflog.Debug(ctx, "Executing multipass command", map[string]any{
		"binary": c.binaryPath,
		"args":   args,
	})

	stdout, stderr, err := c.runner(ctx, nil, c.binaryPath, args...)
	if err != nil {
		return fmt.Errorf("failed to set %s=%s for instance %s: %w, output: %s", key, value, name, err, formatCommandOutput(stdout, stderr))
	}

	return nil
}
