package provider

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/sh05/terraform-provider-multipass/internal/common"
)

// TestAccConcurrentInstanceCreation tests concurrent instance creation.
func TestAccConcurrentInstanceCreation(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}

	const numInstances = 3
	for i := 0; i < numInstances; i++ {
		instanceNum := i
		t.Run(fmt.Sprintf("Instance_%d", instanceNum), func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccConcurrentInstanceConfig(instanceNum),
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(
								fmt.Sprintf("multipass_instance.concurrent_test_%d", instanceNum),
								"name",
								fmt.Sprintf("concurrent-test-%d", instanceNum),
							),
							resource.TestCheckResourceAttrSet(
								fmt.Sprintf("multipass_instance.concurrent_test_%d", instanceNum),
								"id",
							),
						),
					},
				},
			})
		})
	}
}

// TestAccConcurrentSameInstanceAccess tests concurrent access to the same instance.
func TestAccConcurrentSameInstanceAccess(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccConcurrentSameInstanceConfig(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("multipass_instance.shared", "name", "shared-instance"),
				),
			},
			{
				Config: testAccConcurrentSameInstanceAccessConfig(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("multipass_instance.shared", "name", "shared-instance"),
					resource.TestCheckResourceAttr("data.multipass_instance.concurrent1", "name", "shared-instance"),
					resource.TestCheckResourceAttr("data.multipass_instance.concurrent2", "name", "shared-instance"),
					resource.TestCheckResourceAttr("data.multipass_instance.concurrent3", "name", "shared-instance"),
				),
			},
		},
	})
}

// TestAccConcurrentDataSourceQueries tests concurrent data source queries.
func TestAccConcurrentDataSourceQueries(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}

	const numQueries = 5
	for i := 0; i < numQueries; i++ {
		queryNum := i
		t.Run(fmt.Sprintf("Query_%d", queryNum), func(t *testing.T) {
			t.Parallel()
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccConcurrentDataSourceConfig(),
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttrSet("data.multipass_instance.test", "id"),
							resource.TestCheckResourceAttrSet("data.multipass_instance.test", "instances.#"),
						),
					},
				},
			})
		})
	}
}

// TestAccRaceConditionInstanceOperations tests race conditions in instance operations.
func TestAccRaceConditionInstanceOperations(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	testAccPreCheck(t)

	client := NewMultipassClient("")
	instanceName := "race-test-instance"

	opts := &common.LaunchOptions{
		Name:   instanceName,
		Image:  "22.04",
		CPU:    "1",
		Memory: "1G",
		Disk:   "5G",
	}

	t.Run("ConcurrentLaunch", func(t *testing.T) {
		const numAttempts = 3
		var wg sync.WaitGroup
		results := make(chan error, numAttempts)

		for i := 0; i < numAttempts; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results <- client.Launch(context.Background(), opts)
			}()
		}

		wg.Wait()
		close(results)

		successCount := 0
		for err := range results {
			if err == nil {
				successCount++
			}
		}

		if successCount > 1 {
			t.Errorf("Expected only 1 successful launch, got %d", successCount)
		}
	})

	t.Run("ConcurrentOperations", func(t *testing.T) {
		_ = client.Launch(context.Background(), opts)
		defer func() {
			_ = client.DeleteInstance(context.Background(), instanceName, true)
		}()

		var wg sync.WaitGroup
		operationResults := make(chan error, 6)

		ops := []func() error{
			func() error { return client.StartInstance(context.Background(), instanceName) },
			func() error { return client.StopInstance(context.Background(), instanceName) },
			func() error { return client.RestartInstance(context.Background(), instanceName) },
			func() error { _, err := client.GetInstance(context.Background(), instanceName); return err },
			func() error { _, err := client.ListInstances(context.Background()); return err },
			func() error { return client.SuspendInstance(context.Background(), instanceName) },
		}

		for _, op := range ops {
			wg.Add(1)
			go func(fn func() error) {
				defer wg.Done()
				operationResults <- fn()
			}(op)
		}

		wg.Wait()
		close(operationResults)

		for err := range operationResults {
			if err != nil {
				t.Logf("Operation failed (expected in concurrent scenario): %v", err)
			}
		}
	})
}

// TestAccDeadlockPrevention tests that concurrent operations don't cause deadlocks.
func TestAccDeadlockPrevention(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	testAccPreCheck(t)

	client := NewMultipassClient("")
	timeout := time.After(5 * time.Minute)
	done := make(chan struct{})

	go func() {
		const numOperations = 2
		var wg sync.WaitGroup

		for i := 0; i < numOperations; i++ {
			wg.Add(1)
			go func(opNum int) {
				defer wg.Done()

				instanceName := fmt.Sprintf("deadlock-test-%d", opNum)
				opts := &common.LaunchOptions{
					Name:   instanceName,
					Image:  "22.04",
					CPU:    "1",
					Memory: "1G",
					Disk:   "5G",
				}

				_ = client.Launch(context.Background(), opts)
				_, _ = client.GetInstance(context.Background(), instanceName)
				_ = client.StartInstance(context.Background(), instanceName)
				_ = client.StopInstance(context.Background(), instanceName)
				_ = client.DeleteInstance(context.Background(), instanceName, true)
			}(i)
		}

		wg.Wait()
		close(done)
	}()

	select {
	case <-timeout:
		t.Fatal("Test timed out - possible deadlock detected")
	case <-done:
		t.Log("Deadlock prevention test completed successfully")
	}
}

// TestAccConcurrentProviderAccess tests concurrent access through the provider.
func TestAccConcurrentProviderAccess(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccConcurrentProviderAccessConfig(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("multipass_instance.concurrent_1", "name", "concurrent-provider-1"),
					resource.TestCheckResourceAttr("multipass_instance.concurrent_2", "name", "concurrent-provider-2"),
					resource.TestCheckResourceAttr("multipass_instance.concurrent_3", "name", "concurrent-provider-3"),
					resource.TestCheckResourceAttrSet("data.multipass_instance.list", "instances.#"),
				),
			},
		},
	})
}

// TestAccResourceStateConsistency tests that resource state remains consistent across updates.
func TestAccResourceStateConsistency(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStateConsistencyConfig(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("multipass_instance.state_test", "name", "state-consistency-test"),
					resource.TestCheckResourceAttrSet("multipass_instance.state_test", "id"),
					resource.TestCheckResourceAttrSet("multipass_instance.state_test", "state"),
				),
			},
			{
				Config: testAccStateConsistencyConfigUpdated(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("multipass_instance.state_test", "name", "state-consistency-test-updated"),
					resource.TestCheckResourceAttrSet("multipass_instance.state_test", "id"),
				),
			},
		},
	})
}

func testAccConcurrentInstanceConfig(instanceNum int) string {
	return fmt.Sprintf(`
resource "multipass_instance" "concurrent_test_%d" {
  name   = "concurrent-test-%d"
  image  = "22.04"
  cpu    = "1"
  memory = "1G"
  disk   = "5G"
}
`, instanceNum, instanceNum)
}

func testAccConcurrentSameInstanceConfig() string {
	return `
resource "multipass_instance" "shared" {
  name   = "shared-instance"
  image  = "22.04"
  cpu    = "1"
  memory = "1G"
  disk   = "5G"
}
`
}

func testAccConcurrentSameInstanceAccessConfig() string {
	return `
resource "multipass_instance" "shared" {
  name   = "shared-instance"
  image  = "22.04"
  cpu    = "1"
  memory = "1G"
  disk   = "5G"
}

data "multipass_instance" "concurrent1" {
  name = multipass_instance.shared.name
}

data "multipass_instance" "concurrent2" {
  name = multipass_instance.shared.name
}

data "multipass_instance" "concurrent3" {
  name = multipass_instance.shared.name
}
`
}

func testAccConcurrentDataSourceConfig() string {
	return `
data "multipass_instance" "test" {}
`
}

func testAccConcurrentProviderAccessConfig() string {
	return `
resource "multipass_instance" "concurrent_1" {
  name   = "concurrent-provider-1"
  image  = "22.04"
  cpu    = "1"
  memory = "1G"
  disk   = "5G"
}

resource "multipass_instance" "concurrent_2" {
  name   = "concurrent-provider-2"
  image  = "22.04"
  cpu    = "1"
  memory = "1G"
  disk   = "5G"
}

resource "multipass_instance" "concurrent_3" {
  name   = "concurrent-provider-3"
  image  = "22.04"
  cpu    = "1"
  memory = "1G"
  disk   = "5G"
}

data "multipass_instance" "list" {}
`
}

func testAccStateConsistencyConfig() string {
	return `
resource "multipass_instance" "state_test" {
  name   = "state-consistency-test"
  image  = "22.04"
  cpu    = "1"
  memory = "1G"
  disk   = "5G"
}
`
}

func testAccStateConsistencyConfigUpdated() string {
	return `
resource "multipass_instance" "state_test" {
  name   = "state-consistency-test-updated"
  image  = "22.04"
  cpu    = "2"
  memory = "2G"
  disk   = "10G"
}
`
}
