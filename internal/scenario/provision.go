package scenario

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/dbqm45/ev-testing/internal/report"
)

// provision runs target.provision before the fleet connects, e.g. to
// register RFID tags in the CPMS. Each step becomes a check of the bootstrap
// scenario so a failed setup is visible in the report.
func (e *Engine) provision(ctx context.Context) []report.Check {
	steps := e.def.Target.Provision
	if len(steps) == 0 {
		return nil
	}
	e.progress("\n▶ provisioning (%d steps)\n", len(steps))
	var checks []report.Check
	for i, step := range steps {
		name := step.Name
		if name == "" {
			name = fmt.Sprintf("provision step %d", i+1)
		}
		var vars []commandVars
		if step.ForEach == "charger" {
			for _, c := range e.fleet.Chargers {
				vars = append(vars, commandVars{ChargerID: c.ID(), ChargerTag: c.IDTag(), IDTag: c.IDTag(), ConnectorID: 1})
			}
		} else {
			vars = []commandVars{{}}
		}
		conc := step.Concurrency
		if conc <= 0 {
			conc = 20
		}
		var failed atomic.Int64
		var mu sync.Mutex
		var firstErr string
		sem := make(chan struct{}, conc)
		var wg sync.WaitGroup
		for _, v := range vars {
			if ctx.Err() != nil {
				break
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(v commandVars) {
				defer func() { <-sem; wg.Done() }()
				if err := e.doHTTP(ctx, &step.HTTPCommand, v); err != nil {
					failed.Add(1)
					mu.Lock()
					if firstErr == "" {
						firstErr = err.Error()
					}
					mu.Unlock()
				}
			}(v)
		}
		wg.Wait()
		check := report.Check{Name: "provisioning: " + name, Kind: "action", Status: report.Pass,
			Expected: "every request accepted",
			Actual:   fmt.Sprintf("%d/%d requests succeeded", int64(len(vars))-failed.Load(), len(vars))}
		if n := failed.Load(); n > 0 {
			check.Status = report.Fail
			check.Message = "first error: " + strings.TrimSpace(firstErr)
		}
		e.printCheck(check)
		checks = append(checks, check)
	}
	return checks
}
