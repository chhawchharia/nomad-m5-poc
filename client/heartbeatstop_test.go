// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"testing"
	"time"

	"github.com/hashicorp/nomad/ci"
	"github.com/hashicorp/nomad/client/allocrunner"
	"github.com/hashicorp/nomad/client/allocrunner/interfaces"
	"github.com/hashicorp/nomad/client/config"
	"github.com/hashicorp/nomad/helper/uuid"
	"github.com/hashicorp/nomad/nomad/structs"
	"github.com/hashicorp/nomad/testutil"
	"github.com/stretchr/testify/require"
)

func TestHeartbeatStop_allocHook(t *testing.T) {
	ci.Parallel(t)

	server, _, cleanupS1 := testServer(t, nil)
	defer cleanupS1()
	testutil.WaitForLeader(t, server.RPC)

	created := make(chan interfaces.AllocRunner, 1)
	client, cleanupC1 := TestClient(t, func(c *config.Config) {
		c.RPCHandler = server
		// Capture the runner before GC can remove it from the client map.
		c.AllocRunnerFactory = func(cfg *config.AllocRunnerConfig) (interfaces.AllocRunner, error) {
			ar, err := allocrunner.NewAllocRunner(cfg)
			if err == nil {
				created <- ar
			}
			return ar, err
		}
	})
	defer cleanupC1()

	// an allocation, with a tiny lease
	d := 1 * time.Microsecond
	alloc := &structs.Allocation{
		ID:        uuid.Generate(),
		TaskGroup: "foo",
		Job: &structs.Job{
			TaskGroups: []*structs.TaskGroup{
				{
					Name:                      "foo",
					StopAfterClientDisconnect: &d,
				},
			},
		},
		Resources: &structs.Resources{
			CPU:      100,
			MemoryMB: 100,
			DiskMB:   0,
		},
	}

	// Observe expiry via the runner. Do not read the watcher's map or
	// the client's allocs without synchronization.
	err := client.addAlloc(alloc, "")
	require.NoError(t, err)
	ar := <-created
	select {
	case <-ar.DestroyCh():
	case <-time.After(5 * time.Second):
		t.Fatal("runner was not destroyed")
	}
}
