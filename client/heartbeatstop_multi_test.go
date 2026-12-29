// SPDX-License-Identifier: MPL-2.0
package client

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	hclog "github.com/hashicorp/go-hclog"
	"github.com/hashicorp/nomad/client/allocrunner/interfaces"
	"github.com/hashicorp/nomad/nomad/structs"
)

type observedRunner struct {
	interfaces.AllocRunner
	id    string
	calls chan string
}

func (r *observedRunner) Destroy() { r.calls <- r.id }

func TestHeartbeatStop_MultipleExpiry(t *testing.T) {
	for _, n := range []int{1, 2, 8} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			ch := make(chan string, n+1)
			shutdown := make(chan struct{})
			get := func(id string) (interfaces.AllocRunner, error) {
				return &observedRunner{id: id, calls: ch}, nil
			}
			h := newHeartbeatStop(get, time.Second, hclog.NewInterceptLogger(nil), shutdown)
			for i := 0; i < n; i++ {
				h.allocInterval[fmt.Sprint(i)] = 15 * time.Millisecond
			}
			done := make(chan struct{})
			go func() { defer close(done); h.watch() }()
			seen := map[string]bool{}
			timeout := time.After(500 * time.Millisecond)
		loop:
			for len(seen) < n {
				select {
				case id := <-ch:
					if seen[id] {
						t.Errorf("duplicate destroy %s", id)
					}
					seen[id] = true
				case <-timeout:
					break loop
				}
			}
			close(shutdown)
			select {
			case <-done:
			case <-time.After(250 * time.Millisecond):
				buf := make([]byte, 1<<20)
				for _, stack := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
					if strings.Contains(stack, "heartbeatStop).watch") {
						t.Log(stack)
					}
				}
				t.Error("watcher did not exit after shutdown")
			}
			if len(seen) != n {
				t.Errorf("destroyed %d of %d expired allocations", len(seen), n)
			}
		})
	}
}

func TestHeartbeatStop_HookAfterShutdown(t *testing.T) {
	quit := make(chan struct{})
	h := newHeartbeatStop(nil, time.Second, hclog.NewInterceptLogger(nil), quit)
	close(quit)
	d := time.Second
	a := &structs.Allocation{ID: "probe", TaskGroup: "tg", Job: &structs.Job{TaskGroups: []*structs.TaskGroup{{Name: "tg", StopAfterClientDisconnect: &d}}}}
	done := make(chan struct{})
	go func() { defer close(done); h.allocHook(a) }()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		t.Error("allocation registration blocked after shutdown")
	}
}
