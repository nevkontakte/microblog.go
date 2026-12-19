package judge

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// A Result is the outcome of one scenario.
type Result struct {
	Name     string
	Passed   bool
	Log      []string
	Duration time.Duration // the whole scenario
	Phases   Phases
}

// Phases are the durations of the parts of a scenario. A part that didn't run
// has the duration 0.
type Phases struct {
	Setup  time.Duration // start the pair, and wait until it is ready
	Run    time.Duration // the body of the scenario
	Settle time.Duration // wait until the instances finish their work
	Finish time.Duration // stop the pair, and compare the wire
}

// Options configure a run.
type Options struct {
	A, B Impl   // the implementations for the instances "a" and "b"
	Work string // the temporary directory for instances, logs and recordings
	// Golden is the directory of golden recordings. With UpdateGolden, the
	// run writes the golden recordings, and doesn't compare with them.
	Golden       string
	UpdateGolden bool
	// Parallel is the number of scenarios that play at the same time. The
	// default is 1. Each scenario has its own pair, proxy and directory, so
	// scenarios don't share state.
	Parallel int
	// Progress, if not nil, gets the result of each scenario when the
	// scenario ends. Two calls never run at the same time.
	Progress func(Result)
}

// Run plays each scenario on a new pair. A scenario passes if its body passes
// and its wire is equal to the golden recording.
//
// Each scenario has its own directory under Work, with the scenario's name.
// Run empties the directory before the scenario starts. The directory holds:
//   - The two instances and their logs.
//   - All recorded exchanges (exchanges.json).
//   - The wire (wire.jsonl).
//
// Only a restart uses an instance's directory again, in the same scenario.
// Run deletes the directory after the scenario passes. If the scenario
// fails, Run keeps the directory for debugging.
func Run(ctx context.Context, opts Options, scenarios []Scenario) []Result {
	work, err := filepath.Abs(opts.Work) // instances run in their own directories, so the path must be absolute
	if err != nil {
		return []Result{{Name: "setup", Log: []string{err.Error()}}}
	}
	named := map[string]bool{}
	for _, sc := range scenarios {
		if named[sc.Name] {
			panic("two scenarios named " + sc.Name + " would share a directory and a golden recording")
		}
		named[sc.Name] = true
	}
	results := make([]Result, len(scenarios))
	slots := make(chan struct{}, max(opts.Parallel, 1))
	var progress sync.Mutex
	var wg sync.WaitGroup
	for n, sc := range scenarios {
		// Take the slot before the goroutine starts, so that the scenarios
		// start in their order.
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			results[n] = play(ctx, opts, filepath.Join(work, sc.Name), sc)
			if opts.Progress != nil {
				progress.Lock()
				defer progress.Unlock()
				opts.Progress(results[n])
			}
		})
	}
	wg.Wait()
	return results
}

// play runs one scenario on a new pair in dir, and gives the result.
func play(ctx context.Context, opts Options, dir string, sc Scenario) Result {
	start := time.Now()
	var phases Phases
	// phase sets *d to the time since the end of the previous phase.
	last := start
	phase := func(d *time.Duration) {
		now := time.Now()
		*d, last = now.Sub(last), now
	}
	t, err := setUp(ctx, opts.A, opts.B, dir, sc)
	phase(&phases.Setup)
	if err != nil {
		return Result{Name: sc.Name, Log: []string{"SETUP: " + err.Error()}, Duration: time.Since(start), Phases: phases}
	}
	passed := t.run(sc.Run)
	phase(&phases.Run)
	if passed {
		passed = t.run(func(t *T) { t.settle(sc.IncomingErrors) })
		phase(&phases.Settle)
	}
	var ea, eb error
	var stopping sync.WaitGroup
	stopping.Go(func() { ea = t.A.Kill() })
	stopping.Go(func() { eb = t.B.Kill() })
	stopping.Wait()
	if err := errors.Join(ea, eb, t.Proxy.Close()); err != nil {
		t.Errorf("stopping the pair: %v", err)
	}
	exchanges := t.Proxy.Exchanges()
	if err := writeJSON(filepath.Join(dir, "exchanges.json"), exchanges); err != nil {
		t.Errorf("writing exchanges: %v", err)
	}
	keys, err := instanceKeys(dir, "a", "b")
	if err != nil {
		t.Errorf("reading the instances' keys: %v", err)
	}
	records := normalize(exchanges, keys)
	if sc.Unstable != nil {
		records = slices.DeleteFunc(records, sc.Unstable)
	}
	wire := canonical(records, "a", "b")
	if err := writeLines(filepath.Join(dir, "wire.jsonl"), wire); err != nil {
		t.Errorf("writing wire recording: %v", err)
	}
	passed = passed && !t.Failed() && t.checkWire(opts, sc.Name, wire)
	if passed {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("deleting the scenario's directory: %v", err)
			passed = false
		}
	}
	phase(&phases.Finish)
	return Result{Name: sc.Name, Passed: passed, Log: t.Log(), Duration: time.Since(start), Phases: phases}
}

// checkWire compares a scenario's wire with the golden recording. With
// UpdateGolden, it replaces the golden recording.
func (t *T) checkWire(opts Options, name string, wire []string) bool {
	golden := filepath.Join(opts.Golden, name+".jsonl")
	if opts.UpdateGolden {
		if err := writeLines(golden, wire); err != nil {
			t.Logf("FAIL: writing golden recording: %v", err)
			return false
		}
		return true
	}
	b, err := os.ReadFile(golden)
	if err != nil {
		t.Logf("FAIL: no golden wire recording: %v", err)
		return false
	}
	var want []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" {
			want = append(want, l)
		}
	}
	missing, extra := diffWire(want, wire)
	if len(missing) == 0 && len(extra) == 0 {
		return true
	}
	t.Logf("FAIL: wire differs from %s (full recording: wire.jsonl)", golden)
	for _, l := range missing {
		t.Logf("  - %s", truncate(l))
	}
	for _, l := range extra {
		t.Logf("  + %s", truncate(l))
	}
	return false
}

func truncate(s string) string {
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

// setUp starts a new pair for sc in dir. If a step fails, setUp stops all
// that it started.
func setUp(ctx context.Context, implA, implB Impl, dir string, sc Scenario) (_ *T, err error) {
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	proxy, err := NewProxy()
	if err != nil {
		return nil, err
	}
	t := &T{Ctx: ctx, Proxy: proxy, impls: map[string]Impl{}, specs: map[string]Spec{}}
	defer func() {
		if err != nil {
			for _, i := range []Instance{t.A, t.B} {
				if i != nil {
					err = errors.Join(err, i.Kill())
				}
			}
			err = errors.Join(err, proxy.Close())
		}
	}()
	caFile := filepath.Join(dir, "ca.pem")
	if err := proxy.WriteCA(caFile); err != nil {
		return nil, err
	}
	judgeAddr, err := proxy.Listen("judge")
	if err != nil {
		return nil, err
	}
	t.Client = NewClient(judgeAddr, proxy.CertPool())
	visitorAddr, err := proxy.Listen("visitor")
	if err != nil {
		return nil, err
	}
	t.Visitor = NewClient(visitorAddr, proxy.CertPool())

	start := func(impl Impl, name string) (Instance, error) {
		addr, err := proxy.Listen(name)
		if err != nil {
			return nil, err
		}
		spec := Spec{Name: name, Dir: filepath.Join(dir, name), ProxyAddr: addr, CAFile: caFile, Config: sc.Config[name]}
		if err := os.MkdirAll(spec.Dir, 0o755); err != nil {
			return nil, err
		}
		t.impls[name], t.specs[name] = impl, spec
		return t.start(name)
	}
	if t.A, err = start(implA, "a"); err != nil {
		return nil, err
	}
	if t.B, err = start(implB, "b"); err != nil {
		return nil, err
	}
	for _, i := range []Instance{t.A, t.B} {
		if err := t.waitReady(i); err != nil {
			return nil, err
		}
		if err := t.Client.Login(ctx, i); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// start starts the named instance from its spec, and routes the instance's
// host to it.
func (t *T) start(name string) (Instance, error) {
	inst, err := t.impls[name].Start(t.Ctx, t.specs[name])
	if err != nil {
		return nil, err
	}
	t.Proxy.Route(Host(inst), inst.Addr())
	return inst, nil
}

func (t *T) waitReady(i Instance) error {
	deadline := time.Now().Add(Timeout)
	for time.Now().Before(deadline) {
		resp, err := t.Client.Get(t.Ctx, BaseURL(i)+"/.well-known/nodeinfo", "")
		if err == nil && resp.Status == 200 {
			return nil
		}
		select {
		case <-t.Ctx.Done():
			return t.Ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return fmt.Errorf("%s did not become ready", BaseURL(i))
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func writeLines(path string, lines []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// Line makes the line of one result for the terminal: its status, its name,
// and the durations of the scenario and of its phases.
func Line(r Result) string {
	status := "PASS"
	if !r.Passed {
		status = "FAIL"
	}
	p := r.Phases
	return fmt.Sprintf("%s %s (%.1fs: setup %.1fs, run %.1fs, settle %.1fs, finish %.1fs)",
		status, r.Name, r.Duration.Seconds(),
		p.Setup.Seconds(), p.Run.Seconds(), p.Settle.Seconds(), p.Finish.Seconds())
}

// slowest is the number of the slowest scenarios that Summary names.
const slowest = 10

// Summary makes a text of results for the terminal: the failed scenarios with
// their logs, the slowest scenarios, and the counts. It also reports whether
// all scenarios passed.
func Summary(results []Result) (string, bool) {
	var b strings.Builder
	failed := 0
	for _, r := range results {
		if r.Passed {
			continue
		}
		failed++
		fmt.Fprintln(&b, Line(r))
		for _, l := range r.Log {
			fmt.Fprintf(&b, "    %s\n", l)
		}
	}
	bySpeed := slices.SortedFunc(slices.Values(results), func(x, y Result) int {
		return cmp.Compare(y.Duration, x.Duration)
	})
	fmt.Fprintln(&b, "The slowest scenarios:")
	for _, r := range bySpeed[:min(slowest, len(bySpeed))] {
		fmt.Fprintf(&b, "    %s\n", Line(r))
	}
	fmt.Fprintf(&b, "%d passed, %d failed\n", len(results)-failed, failed)
	return b.String(), failed == 0
}
