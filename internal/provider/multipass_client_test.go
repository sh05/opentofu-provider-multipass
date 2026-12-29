package provider

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sh05/terraform-provider-multipass/internal/common"
)

func TestNewMultipassClient(t *testing.T) {
	client := NewMultipassClient("")
	if client.binaryPath != "multipass" {
		t.Errorf("Expected binary path to be 'multipass', got %s", client.binaryPath)
	}
	if client.runner == nil {
		t.Error("Expected runner to be initialized")
	}

	customPath := "/usr/local/bin/multipass"
	client = NewMultipassClient(customPath)
	if client.binaryPath != customPath {
		t.Errorf("Expected binary path to be '%s', got %s", customPath, client.binaryPath)
	}
}

func TestMultipassClientLaunchArgs(t *testing.T) {
	t.Run("full options", func(t *testing.T) {
		var gotBin string
		var gotArgs []string
		client := NewMultipassClientWithRunner("/usr/local/bin/multipass", func(_ context.Context, _ io.Reader, name string, args ...string) ([]byte, []byte, error) {
			gotBin = name
			gotArgs = args
			return nil, nil, nil
		})

		err := client.Launch(context.Background(), &common.LaunchOptions{
			Name:      "test-vm",
			Image:     "24.04",
			CPU:       "2",
			Memory:    "2G",
			Disk:      "10G",
			CloudInit: "./cloud-init.yaml",
			Timeout:   "15m0s",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if gotBin != "/usr/local/bin/multipass" {
			t.Fatalf("binary = %q, want %q", gotBin, "/usr/local/bin/multipass")
		}
		wantArgs := []string{
			"launch", "24.04",
			"--name", "test-vm",
			"--cpus", "2",
			"--memory", "2G",
			"--disk", "10G",
			"--cloud-init", "./cloud-init.yaml",
			"--timeout", "900",
		}
		if !reflect.DeepEqual(gotArgs, wantArgs) {
			t.Fatalf("args = %v, want %v", gotArgs, wantArgs)
		}
	})

	t.Run("minimal options", func(t *testing.T) {
		var gotArgs []string
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			gotArgs = args
			return nil, nil, nil
		})

		if err := client.Launch(context.Background(), &common.LaunchOptions{Name: "min-vm"}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		wantArgs := []string{"launch", "--name", "min-vm"}
		if !reflect.DeepEqual(gotArgs, wantArgs) {
			t.Fatalf("args = %v, want %v", gotArgs, wantArgs)
		}
	})

	t.Run("inline cloud_init_content uses stdin", func(t *testing.T) {
		var gotArgs []string
		var gotStdin string
		content := "#cloud-config\npackages:\n  - curl\n"
		client := NewMultipassClientWithRunner("", func(_ context.Context, stdin io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			gotArgs = args
			if stdin == nil {
				t.Fatal("expected non-nil stdin for cloud_init_content")
			}
			b, err := io.ReadAll(stdin)
			if err != nil {
				t.Fatalf("failed reading stdin: %v", err)
			}
			gotStdin = string(b)
			return nil, nil, nil
		})

		err := client.Launch(context.Background(), &common.LaunchOptions{
			Name:             "inline-vm",
			CloudInitContent: content,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		wantArgs := []string{"launch", "--name", "inline-vm", "--cloud-init", "-"}
		if !reflect.DeepEqual(gotArgs, wantArgs) {
			t.Fatalf("args = %v, want %v", gotArgs, wantArgs)
		}
		if gotStdin != content {
			t.Fatalf("stdin = %q, want %q", gotStdin, content)
		}
	})

	t.Run("conflicting cloud_init and cloud_init_content rejected", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			t.Fatal("runner must not be called on conflicting cloud_init options")
			return nil, nil, nil
		})

		err := client.Launch(context.Background(), &common.LaunchOptions{
			Name:             "conflict-vm",
			CloudInit:        "./cloud-init.yaml",
			CloudInitContent: "#cloud-config\n",
		})
		if err == nil || !strings.Contains(err.Error(), "cannot both be specified") {
			t.Fatalf("expected conflict error, got: %v", err)
		}
	})

	t.Run("bridged and multiple networks", func(t *testing.T) {
		var gotArgs []string
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			gotArgs = args
			return nil, nil, nil
		})

		err := client.Launch(context.Background(), &common.LaunchOptions{
			Name:    "net-vm",
			Bridged: true,
			Networks: []common.NetworkOptions{
				{Name: "en0", Mode: "manual", MAC: "52:54:00:ab:cd:ef"},
				{Name: "en1"},
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := []string{
			"launch", "--name", "net-vm",
			"--bridged",
			"--network", "name=en0,mode=manual,mac=52:54:00:ab:cd:ef",
			"--network", "name=en1",
		}
		if !reflect.DeepEqual(gotArgs, want) {
			t.Fatalf("args = %v, want %v", gotArgs, want)
		}
	})

	t.Run("command failure includes stderr", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte("launch failed: image not found"), errors.New("exit status 2")
		})

		err := client.Launch(context.Background(), &common.LaunchOptions{Name: "fail-vm", Image: "bad"})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !strings.Contains(err.Error(), "image not found") {
			t.Fatalf("expected stderr in error, got: %v", err)
		}
	})
}

func TestMultipassClientInvalidTimeout(t *testing.T) {
	client := NewMultipassClientWithRunner("multipass", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
		return nil, nil, nil
	})

	testCases := []struct {
		name    string
		timeout string
		wantErr bool
	}{
		{name: "Invalid duration format", timeout: "invalid-duration", wantErr: true},
		{name: "Empty timeout", timeout: "", wantErr: false},
		{name: "Negative duration", timeout: "-5m", wantErr: true},
		{name: "Zero duration", timeout: "0s", wantErr: true},
		{name: "Valid duration", timeout: "10m", wantErr: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := client.Launch(context.Background(), &common.LaunchOptions{
				Name:    "test-instance",
				Image:   "22.04",
				Timeout: tc.timeout,
			})
			if tc.wantErr && err == nil {
				t.Error("Expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Errorf("Unexpected error: %v", err)
			}
		})
	}
}

func TestDurationToSecondsEdgeCases(t *testing.T) {
	client := NewMultipassClient("multipass")

	testCases := []struct {
		name     string
		duration string
		want     string
		wantErr  bool
	}{
		{name: "Valid minutes", duration: "5m", want: "300"},
		{name: "Valid seconds", duration: "30s", want: "30"},
		{name: "Valid sub-second rounds up", duration: "500ms", want: "1"},
		{name: "Valid hours", duration: "2h", want: "7200"},
		{name: "Valid mixed", duration: "1h30m45s", want: "5445"},
		{name: "Invalid format", duration: "abc", wantErr: true},
		{name: "Empty string", duration: "", wantErr: true},
		{name: "Just number", duration: "123", wantErr: true},
		{name: "Negative", duration: "-5m", wantErr: true},
		{name: "Zero", duration: "0s", wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.durationToSeconds(tc.duration)
			if tc.wantErr {
				if err == nil {
					t.Errorf("Expected error for %q, got %q", tc.duration, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMultipassClientGetInstance(t *testing.T) {
	t.Run("multipass 1.15 object format", func(t *testing.T) {
		payload := `{
			"errors": [],
			"info": {
				"dev-vm": {
					"state": "Running",
					"ipv4": ["192.168.64.5"],
					"release": "Ubuntu 24.04 LTS",
					"image_hash": "abc123",
					"cpu_count": "2",
					"load": [0.1, 0.2, 0.3],
					"disks": {"sda1": {"used": "1000", "total": "5000"}},
					"memory": {"used": 512, "total": 2048}
				}
			}
		}`
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			want := []string{"info", "dev-vm", "--format", "json"}
			if !reflect.DeepEqual(args, want) {
				t.Fatalf("args = %v, want %v", args, want)
			}
			return []byte(payload), nil, nil
		})

		inst, err := client.GetInstance(context.Background(), "dev-vm")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if inst.Name != "dev-vm" {
			t.Errorf("Name = %q, want %q", inst.Name, "dev-vm")
		}
		if inst.State != "Running" {
			t.Errorf("State = %q, want Running", inst.State)
		}
		if string(inst.CPUCount) != "2" {
			t.Errorf("CPUCount = %q, want 2", inst.CPUCount)
		}
		if inst.Disks["sda1"].Total != 5000 || inst.Disks["sda1"].Used != 1000 {
			t.Errorf("unexpected Disks: %+v", inst.Disks)
		}
		if inst.Memory == nil || inst.Memory.Used != 512 || inst.Memory.Total != 2048 {
			t.Errorf("unexpected Memory: %+v", inst.Memory)
		}
	})

	t.Run("multipass 1.17 array disks and numeric cpu_count", func(t *testing.T) {
		payload := `{
			"info": {
				"calm-squirrel": {
					"state": "Running",
					"image_release": "26.04 LTS",
					"release": "Ubuntu 26.04 LTS",
					"cpu_count": 4,
					"disks": [{"sda1": {"used": 2402924032, "total": 5120138752}}],
					"memory": {"usage": 178364416, "total": 996544512},
					"ipv4": ["10.97.0.76"],
					"mounts": {
						"/mnt/work": {
							"source_path": "/Users/me/work",
							"uid_mappings": ["501:default"],
							"gid_mappings": ["20:default"]
						}
					}
				}
			}
		}`
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(payload), nil, nil
		})

		inst, err := client.GetInstance(context.Background(), "calm-squirrel")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if inst.Name != "calm-squirrel" {
			t.Errorf("Name = %q, want calm-squirrel", inst.Name)
		}
		if string(inst.CPUCount) != "4" {
			t.Errorf("CPUCount = %q, want 4", inst.CPUCount)
		}
		if inst.ImageRelease != "26.04 LTS" {
			t.Errorf("ImageRelease = %q, want 26.04 LTS", inst.ImageRelease)
		}
		if inst.Disks["sda1"].Total != 5120138752 {
			t.Errorf("unexpected Disks: %+v", inst.Disks)
		}
		if inst.Memory == nil || inst.Memory.Usage != 178364416 {
			t.Errorf("unexpected Memory: %+v", inst.Memory)
		}
		m, ok := inst.Mounts["/mnt/work"]
		if !ok || m.SourcePath != "/Users/me/work" || len(m.UIDMappings) != 1 || m.UIDMappings[0] != "501:default" {
			t.Errorf("unexpected Mounts: %+v", inst.Mounts)
		}
	})

	t.Run("array entry format", func(t *testing.T) {
		payload := `{"info": {"arr-vm": [{"state": "Stopped", "release": "Ubuntu 24.04 LTS", "cpu_count": 1, "ipv4": []}]}}`
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(payload), nil, nil
		})

		inst, err := client.GetInstance(context.Background(), "arr-vm")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if inst.Name != "arr-vm" || inst.State != "Stopped" {
			t.Fatalf("unexpected instance: %+v", inst)
		}
	})

	t.Run("does not exist stderr returns ErrInstanceNotFound", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte("info failed: The following errors occurred:\ninstance \"ghost\" does not exist\n"), errors.New("exit status 2")
		})

		inst, err := client.GetInstance(context.Background(), "ghost")
		if inst != nil {
			t.Fatalf("expected nil instance, got %+v", inst)
		}
		if !errors.Is(err, ErrInstanceNotFound) {
			t.Fatalf("expected ErrInstanceNotFound, got: %v", err)
		}
		if !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("expected stderr detail in error, got: %v", err)
		}
	})

	t.Run("json errors with does not exist returns ErrInstanceNotFound", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"errors":["instance \"ghost\" does not exist"],"info":{}}`), nil, nil
		})

		_, err := client.GetInstance(context.Background(), "ghost")
		if !errors.Is(err, ErrInstanceNotFound) {
			t.Fatalf("expected ErrInstanceNotFound, got: %v", err)
		}
	})

	t.Run("empty name rejected", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			t.Fatal("runner should not be called for empty name")
			return nil, nil, nil
		})
		if _, err := client.GetInstance(context.Background(), ""); err == nil {
			t.Fatal("expected error for empty name")
		}
	})

	t.Run("invalid json returns error", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte("{not-json"), nil, nil
		})
		if _, err := client.GetInstance(context.Background(), "dev-vm"); err == nil {
			t.Fatal("expected JSON parse error")
		}
	})
}

func TestMultipassClientListInstances(t *testing.T) {
	t.Run("normal list", func(t *testing.T) {
		payload := `{"list":[{"name":"vm1","state":"Running","ipv4":["192.168.64.2"],"release":"24.04 LTS"}]}`
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			want := []string{"list", "--format", "json"}
			if !reflect.DeepEqual(args, want) {
				t.Fatalf("args = %v, want %v", args, want)
			}
			return []byte(payload), nil, nil
		})

		list, err := client.ListInstances(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(list) != 1 || list[0].Name != "vm1" {
			t.Fatalf("unexpected list: %+v", list)
		}
	})

	t.Run("null list returns empty non-nil slice", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"list":null}`), nil, nil
		})

		list, err := client.ListInstances(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if list == nil || len(list) != 0 {
			t.Fatalf("expected empty non-nil slice, got %#v", list)
		}
	})

	t.Run("command error includes stderr", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte("daemon unavailable"), errors.New("exit status 1")
		})

		_, err := client.ListInstances(context.Background())
		if err == nil || !strings.Contains(err.Error(), "daemon unavailable") {
			t.Fatalf("expected stderr in error, got: %v", err)
		}
	})
}

func TestMultipassClientDeleteInstance(t *testing.T) {
	t.Run("purge uses single scoped command", func(t *testing.T) {
		calls := 0
		var gotArgs []string
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			calls++
			gotArgs = args
			return nil, nil, nil
		})

		if err := client.DeleteInstance(context.Background(), "target-vm", true); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if calls != 1 {
			t.Fatalf("expected 1 command call (no global purge), got %d", calls)
		}
		want := []string{"delete", "--purge", "target-vm"}
		if !reflect.DeepEqual(gotArgs, want) {
			t.Fatalf("args = %v, want %v", gotArgs, want)
		}
	})

	t.Run("without purge", func(t *testing.T) {
		var gotArgs []string
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			gotArgs = args
			return nil, nil, nil
		})

		if err := client.DeleteInstance(context.Background(), "target-vm", false); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"delete", "target-vm"}
		if !reflect.DeepEqual(gotArgs, want) {
			t.Fatalf("args = %v, want %v", gotArgs, want)
		}
	})

	t.Run("not found returns ErrInstanceNotFound", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte(`instance "missing" does not exist`), errors.New("exit status 2")
		})

		err := client.DeleteInstance(context.Background(), "missing", true)
		if !errors.Is(err, ErrInstanceNotFound) {
			t.Fatalf("expected ErrInstanceNotFound, got: %v", err)
		}
	})
}

func TestMultipassClientLifecycleCommands(t *testing.T) {
	tests := []struct {
		name    string
		call    func(c *MultipassClient, ctx context.Context, vm string) error
		wantCmd string
		wantErr string
	}{
		{name: "start", call: (*MultipassClient).StartInstance, wantCmd: "start", wantErr: "failed to start instance"},
		{name: "stop", call: (*MultipassClient).StopInstance, wantCmd: "stop", wantErr: "failed to stop instance"},
		{name: "suspend", call: (*MultipassClient).SuspendInstance, wantCmd: "suspend", wantErr: "failed to suspend instance"},
		{name: "restart", call: (*MultipassClient).RestartInstance, wantCmd: "restart", wantErr: "failed to restart instance"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotArgs []string
			okClient := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
				gotArgs = args
				return nil, nil, nil
			})
			if err := tc.call(okClient, context.Background(), "my-vm"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := []string{tc.wantCmd, "my-vm"}
			if !reflect.DeepEqual(gotArgs, want) {
				t.Fatalf("args = %v, want %v", gotArgs, want)
			}

			failClient := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
				return nil, []byte("boom"), errors.New("exit status 1")
			})
			err := tc.call(failClient, context.Background(), "my-vm")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), "boom") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestMultipassClientMountAndUnmount(t *testing.T) {
	t.Run("mount with options", func(t *testing.T) {
		var gotArgs []string
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			gotArgs = args
			return nil, nil, nil
		})

		err := client.MountInstance(context.Background(), "dev-vm", common.MountOptions{
			Source:  "/host/src",
			Target:  "/guest/dst",
			Type:    "native",
			UIDMaps: []string{"501:1000"},
			GIDMaps: []string{"20:1000"},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := []string{"mount", "--type", "native", "--uid-map", "501:1000", "--gid-map", "20:1000", "/host/src", "dev-vm:/guest/dst"}
		if !reflect.DeepEqual(gotArgs, want) {
			t.Fatalf("args = %v, want %v", gotArgs, want)
		}
	})

	t.Run("mount error includes stderr", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte("mount failed: permission denied"), errors.New("exit status 2")
		})
		err := client.MountInstance(context.Background(), "dev-vm", common.MountOptions{Source: "/a", Target: "/b"})
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("expected stderr in error, got: %v", err)
		}
	})

	t.Run("unmount uses umount command", func(t *testing.T) {
		var gotArgs []string
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			gotArgs = args
			return nil, nil, nil
		})
		if err := client.UnmountInstance(context.Background(), "dev-vm", "/guest/dst"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"umount", "dev-vm:/guest/dst"}
		if !reflect.DeepEqual(gotArgs, want) {
			t.Fatalf("args = %v, want %v", gotArgs, want)
		}
	})
}

func TestMultipassClientListNetworks(t *testing.T) {
	t.Run("normal list", func(t *testing.T) {
		payload := `{"list":[{"name":"en0","type":"ethernet","description":"Ethernet"},{"name":"en1","type":"wifi","description":"Wi-Fi"}]}`
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			want := []string{"networks", "--format", "json"}
			if !reflect.DeepEqual(args, want) {
				t.Fatalf("args = %v, want %v", args, want)
			}
			return []byte(payload), nil, nil
		})

		nets, err := client.ListNetworks(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(nets) != 2 || nets[0].Name != "en0" || nets[1].Type != "wifi" {
			t.Fatalf("unexpected networks: %+v", nets)
		}
	})

	t.Run("null list returns empty non-nil slice", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return []byte(`{"list":null}`), nil, nil
		})
		nets, err := client.ListNetworks(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if nets == nil || len(nets) != 0 {
			t.Fatalf("expected empty non-nil slice, got %#v", nets)
		}
	})

	t.Run("command error includes stderr", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte("networks unavailable"), errors.New("exit status 1")
		})
		_, err := client.ListNetworks(context.Background())
		if err == nil || !strings.Contains(err.Error(), "networks unavailable") {
			t.Fatalf("expected stderr in error, got: %v", err)
		}
	})
}

func TestMultipassClientSetInstanceConfig(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var gotArgs []string
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, args ...string) ([]byte, []byte, error) {
			gotArgs = args
			return nil, nil, nil
		})
		if err := client.SetInstanceConfig(context.Background(), "dev-vm", "memory", "4G"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{"set", "local.dev-vm.memory=4G"}
		if !reflect.DeepEqual(gotArgs, want) {
			t.Fatalf("args = %v, want %v", gotArgs, want)
		}
	})

	t.Run("error includes stderr", func(t *testing.T) {
		client := NewMultipassClientWithRunner("", func(_ context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
			return nil, []byte("cannot resize running instance"), errors.New("exit status 2")
		})
		err := client.SetInstanceConfig(context.Background(), "dev-vm", "disk", "20G")
		if err == nil || !strings.Contains(err.Error(), "cannot resize running instance") {
			t.Fatalf("expected stderr in error, got: %v", err)
		}
	})
}

func TestMultipassClientContextPropagation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	client := NewMultipassClientWithRunner("", func(gotCtx context.Context, _ io.Reader, _ string, _ ...string) ([]byte, []byte, error) {
		if gotCtx.Err() == nil {
			t.Error("expected canceled context to be propagated to runner")
		}
		return nil, nil, gotCtx.Err()
	})

	err := client.Launch(ctx, &common.LaunchOptions{Name: "ctx-vm"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got: %v", err)
	}
}

func TestMultipassClientWithNonExistentBinary(t *testing.T) {
	client := NewMultipassClient("/non/existent/binary")

	err := client.Launch(context.Background(), &common.LaunchOptions{
		Name:  "test-instance",
		Image: "22.04",
	})
	if err == nil {
		t.Error("Expected error when using non-existent binary, got nil")
	}
	if !strings.Contains(err.Error(), "failed to launch instance") {
		t.Errorf("Expected error message to contain 'failed to launch instance', got: %s", err.Error())
	}
}

func TestMultipassClientWithPermissionError(t *testing.T) {
	tempDir := t.TempDir()
	fakeBinary := filepath.Join(tempDir, "fake-multipass")
	if err := os.WriteFile(fakeBinary, []byte("#!/bin/sh\necho test"), 0644); err != nil {
		t.Fatalf("Failed to create fake binary: %v", err)
	}

	client := NewMultipassClient(fakeBinary)
	err := client.Launch(context.Background(), &common.LaunchOptions{
		Name:  "test-instance",
		Image: "22.04",
	})
	if err == nil {
		t.Error("Expected error due to permission denied, got nil")
	}
	if !strings.Contains(err.Error(), "failed to launch instance") {
		t.Errorf("Expected error message to contain 'failed to launch instance', got: %s", err.Error())
	}
}
