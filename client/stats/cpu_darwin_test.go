// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build darwin && arm64 && cgo

package stats

import (
	"runtime"
	"testing"

	helper "github.com/hashicorp/nomad/helper/stats"

	"github.com/shoenig/test/must"
)

func TestCPU_Init(t *testing.T) {
	must.NoError(t, Init(0))
}

func TestCPU_CPUNumCores(t *testing.T) {
	must.NoError(t, Init(0))
	big, little := CPUNumCores()
	must.Between(t, 4, big, 32)
	must.Between(t, 2, little, 32)
	must.Eq(t, runtime.NumCPU(), big+little)
}

func TestCPU_CPUMHzPerCore(t *testing.T) {
	must.NoError(t, Init(0))
	big, little := CPUMHzPerCore()
	must.Between(t, 3_000, big, 6_000)
	must.Between(t, 2_000, little, 6_000)
}

func TestCPU_CPUModelName(t *testing.T) {
	must.NoError(t, Init(0))
	name := CPUModelName()
	must.NotEq(t, "", name)
}

func TestCPU_TotalTicks(t *testing.T) {
	must.NoError(t, Init(0))
	ticks := helper.CpuTotalTicks()
	must.Positive(t, ticks)
	p, e := CPUNumCores()
	pm, em := CPUMHzPerCore()
	must.Eq(t, uint64(p)*pm+uint64(e)*em, ticks)
}
