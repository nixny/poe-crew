package main

import (
	"net"
	"sync"
	"testing"
)

// Many openings of the dashboard at the same moment (a double click, the tray and the window together) start it
// once and all succeed. Before, each found no dashboard yet and all but one failed on the port.
func TestEnsureDashAtOnce(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:"+itoa(dashPort))
	if err != nil {
		t.Skip("the dashboard's port is in use on this machine (a running Crew app)")
	}
	ln.Close()
	a := testApp(t)
	t.Cleanup(a.stopDash)
	var wg sync.WaitGroup
	errs := make([]error, 10)
	for i := range errs {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = a.ensureDash() }()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("opening %d: %v", i, err)
		}
	}
}
