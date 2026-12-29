// SPDX-License-Identifier: MPL-2.0

package allocrunner

import (
	"sync"
	"testing"

	"github.com/hashicorp/nomad/nomad/mock"
)

func TestConcurrentInitialAllocState(t *testing.T) {
	conf, cleanup := testAllocRunnerConfig(t, mock.BatchAlloc())
	defer cleanup()
	ar, err := NewAllocRunner(conf)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < 50; j++ {
				ar.AllocState()
			}
		}()
	}
	close(start)
	wg.Wait()
}
