// SPDX-License-Identifier: MPL-2.0

// Command cpucheck verifies Nomad's client CPU data without starting an agent.
package main

import (
	"fmt"
	"log"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/hashicorp/nomad/client/stats"
	helper "github.com/hashicorp/nomad/helper/stats"
)

func sysctl(key string) string {
	out, err := exec.Command("/usr/sbin/sysctl", "-n", key).Output()
	if err != nil {
		log.Fatalf("sysctl %s: %v", key, err)
	}
	return strings.TrimSpace(string(out))
}

func main() {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		log.Fatal("requires Apple Silicon")
	}
	if err := stats.Init(0); err != nil {
		log.Fatal(err)
	}
	model := stats.CPUModelName()
	p, e := stats.CPUNumCores()
	pm, em := stats.CPUMHzPerCore()
	total := helper.CpuTotalTicks()
	fmt.Printf("%s: cluster 0 = %d x %d MHz, cluster 1 = %d x %d MHz, total = %d MHz\n", model, p, pm, e, em, total)
	if model == "" || model != sysctl("machdep.cpu.brand_string") ||
		strconv.Itoa(p+e) != sysctl("hw.physicalcpu") ||
		strconv.Itoa(p) != sysctl("hw.perflevel0.physicalcpu") ||
		strconv.Itoa(e) != sysctl("hw.perflevel1.physicalcpu") {
		log.Fatal("Nomad CPU model or core counts differ from macOS")
	}
	// A missing property can return zero. kHz misinterpreted as Hz can
	// return single-digit MHz. Reject both before applying any override.
	if p <= 0 || e <= 0 || pm < 1000 || em < 1000 || pm > 6500 || em > 6500 ||
		total != uint64(p)*pm+uint64(e)*em {
		log.Fatal("implausible CPU frequencies or inconsistent total")
	}
}
