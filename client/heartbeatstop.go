// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"sync"
	"time"

	hclog "github.com/hashicorp/go-hclog"

	"github.com/hashicorp/nomad/client/allocrunner/interfaces"
	"github.com/hashicorp/nomad/nomad/structs"
)

type heartbeatStop struct {
	lastOk        time.Time
	startupGrace  time.Time
	allocInterval map[string]time.Duration
	wake          chan struct{}
	getRunner     func(string) (interfaces.AllocRunner, error)
	logger        hclog.InterceptLogger
	shutdownCh    chan struct{}
	lock          *sync.RWMutex
}

func newHeartbeatStop(
	getRunner func(string) (interfaces.AllocRunner, error),
	timeout time.Duration,
	logger hclog.InterceptLogger,
	shutdownCh chan struct{}) *heartbeatStop {

	h := &heartbeatStop{
		startupGrace:  time.Now().Add(timeout),
		allocInterval: make(map[string]time.Duration),
		wake:          make(chan struct{}, 1),
		getRunner:     getRunner,
		logger:        logger,
		shutdownCh:    shutdownCh,
		lock:          &sync.RWMutex{},
	}

	return h
}

// allocHook is called after (re)storing a new AllocRunner in the client. It registers the
// allocation to be stopped if the taskgroup is configured appropriately
func (h *heartbeatStop) allocHook(alloc *structs.Allocation) {
	tg := allocTaskGroup(alloc)
	if tg.StopAfterClientDisconnect == nil || *tg.StopAfterClientDisconnect <= 0 {
		return
	}
	// The caller may hold Client.allocLock. The watcher needs that lock to
	// look up a runner, so registration must never wait for the watcher.
	h.lock.Lock()
	h.allocInterval[alloc.ID] = *tg.StopAfterClientDisconnect
	h.lock.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// shouldStop is called on a restored alloc to determine if lastOk is sufficiently in the
// past that it should be prevented from restarting
func (h *heartbeatStop) shouldStop(alloc *structs.Allocation) bool {
	tg := allocTaskGroup(alloc)
	if tg.StopAfterClientDisconnect != nil && *tg.StopAfterClientDisconnect > 0 {
		return h.shouldStopAfter(time.Now(), *tg.StopAfterClientDisconnect)
	}
	return false
}

func (h *heartbeatStop) shouldStopAfter(now time.Time, interval time.Duration) bool {
	lastOk := h.getLastOk()
	if lastOk.IsZero() {
		return now.After(h.startupGrace)
	}
	return now.After(lastOk.Add(interval))
}

// watch is the sole consumer of expiry events. Process all due entries
// directly instead of sending to a channel drained by this same goroutine.
func (h *heartbeatStop) watch() {
	h.setLastOk(time.Now())
	for {
		interval := 5 * time.Second
		h.lock.RLock()
		for _, d := range h.allocInterval {
			if d < interval {
				interval = d
			}
		}
		h.lock.RUnlock()

		timer := time.NewTimer(interval)
		select {
		case <-h.shutdownCh:
			timer.Stop()
			return
		case <-h.wake:
			timer.Stop()
		case <-timer.C:
		}

		// Never hold h.lock across a runner lookup or Destroy. A slow
		// lookup must not prevent concurrent registration or heartbeats.
		now := time.Now()
		var due []string
		h.lock.RLock()
		for id, d := range h.allocInterval {
			if now.After(h.lastOk.Add(d)) {
				due = append(due, id)
			}
		}
		h.lock.RUnlock()

		for _, id := range due {
			select {
			case <-h.shutdownCh:
				return
			default:
			}
			if err := h.stopAlloc(id); err != nil && !structs.IsErrUnknownAllocation(err) {
				h.logger.Warn("error stopping on heartbeat timeout", "alloc", id, "error", err)
				continue
			}
			h.lock.Lock()
			delete(h.allocInterval, id)
			h.lock.Unlock()
		}
	}
}

// setLastOk sets the last known good heartbeat time to the current time, and persists that time to disk
func (h *heartbeatStop) setLastOk(t time.Time) {
	h.lock.Lock()
	defer h.lock.Unlock()
	h.lastOk = t
}

func (h *heartbeatStop) getLastOk() time.Time {
	h.lock.RLock()
	defer h.lock.RUnlock()
	return h.lastOk
}

// stopAlloc actually stops the allocation
func (h *heartbeatStop) stopAlloc(allocID string) error {
	runner, err := h.getRunner(allocID)
	if err != nil {
		return err
	}

	h.logger.Debug("stopping alloc for stop_after_client_disconnect", "alloc", allocID)

	runner.Destroy()
	return nil
}

func allocTaskGroup(alloc *structs.Allocation) *structs.TaskGroup {
	for _, tg := range alloc.Job.TaskGroups {
		if tg.Name == alloc.TaskGroup {
			return tg
		}
	}
	return nil
}
