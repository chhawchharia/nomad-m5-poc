// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package stats

import (
	"testing"
	"time"

	"github.com/hashicorp/nomad/ci"
)

func TestCpuStatsPercent(t *testing.T) {
	ci.Parallel(t)

	cs := NewCpuStats()
	cs.Percent(79.7)
	time.Sleep(1 * time.Second)
	percent := cs.Percent(80.69)
	expectedPercent := 98.00
	if percent < expectedPercent && percent > (expectedPercent+1.00) {
		t.Fatalf("expected: %v, actual: %v", expectedPercent, percent)
	}
}

// Fingerprinters can update the shared capacity while clients read CPU usage.
func TestConcurrentCpuTotalTicks(t *testing.T) {
	defer SetCpuTotalTicks(CpuTotalTicks())
	SetCpuTotalTicks(1000)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			SetCpuTotalTicks(2000)
		}
	}()
	for i := 0; i < 1000; i++ {
		if n := CpuTotalTicks(); n != 1000 && n != 2000 {
			t.Errorf("unexpected CPU capacity %d", n)
			break
		}
	}
	<-done
}
