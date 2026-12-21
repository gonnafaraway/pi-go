package replica

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

type scheduleCase struct {
	// Each pair gives a time in milliseconds and an urgent flag.
	Times    [][2]int `json:"times"`
	Failures int      `json:"failures"`
	End      int      `json:"end"`
	Cap      int      `json:"cap"`
}

type scheduleReport struct {
	Attempts []int
	Failed   int
}

func schedules() []scheduleCase {
	var busy [][2]int
	for ms := 0; ms < 60000; ms += 100 {
		busy = append(busy, [2]int{ms, 1})
	}
	busy = append(busy, [2]int{120000, 1})
	return []scheduleCase{
		{Times: [][2]int{{0, 0}, {0, 0}, {4000, 1}}, End: 9200},
		{Times: [][2]int{{0, 1}}, Failures: 2, End: 65000},
		{Times: busy, Failures: 6, End: 120300},
		{Times: [][2]int{{0, 1}, {500, 0}, {1400, 1}, {5200, 1}}, Failures: 4, Cap: 1500, End: 7000},
		{Times: [][2]int{{0, 0}, {800, 0}, {1200, 0}}, End: 5100},
		{Times: [][2]int{{0, 0}, {20, 1}}, End: 100},
	}
}

func replaySchedule(t *testing.T, c scheduleCase) scheduleReport {
	t.Helper()
	var report scheduleReport
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		s, err := NewFlushScheduler(FlushOptions{
			MaxRetry: time.Duration(c.Cap) * time.Millisecond,
			Flush: func() error {
				report.Attempts = append(report.Attempts, int(time.Since(start).Milliseconds()))
				if len(report.Attempts) <= c.Failures {
					return errors.New("offline")
				}
				return nil
			},
			OnError: func(error) { report.Failed++ },
		})
		if err != nil {
			t.Fatal(err)
		}
		advance := func(ms int) {
			time.Sleep(time.Duration(ms)*time.Millisecond - time.Since(start))
			synctest.Wait()
		}
		for _, event := range c.Times {
			advance(event[0])
			s.Notify(event[1] != 0)
		}
		advance(c.End)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	})
	return report
}

func TestFlushSchedule(t *testing.T) {
	expected := [][]int{
		{4200, 9200},
		{200, 1200, 3200, 65000},
		{200, 1200, 3200, 7200, 15200, 31200, 63200, 120200, 120300},
		{200, 1200, 2700, 4200, 5700, 7000},
		{5000, 5100},
		{100},
	}
	for i, c := range schedules() {
		got := replaySchedule(t, c)
		if !slices.Equal(got.Attempts, expected[i]) || got.Failed != c.Failures {
			t.Fatalf("case %d: %+v", i, got)
		}
	}
}

func TestFlushScheduleAgainstPi(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to original Pi checkout")
	}
	cases := schedules()
	raw, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join("..", "..", "..", "..", "benchmarks", "chord-scheduler.mjs")
	cmd := exec.CommandContext(t.Context(), "node", "--no-warnings", "--experimental-strip-types", script, root)
	cmd.Stdin = bytes.NewReader(raw)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(output))
	}
	var expected []scheduleReport
	if err := json.Unmarshal(output, &expected); err != nil || len(expected) != len(cases) {
		t.Fatal(err, len(expected))
	}
	for i, c := range cases {
		if got := replaySchedule(t, c); !reflect.DeepEqual(got, expected[i]) {
			t.Errorf("%d: got %+v, Pi returned %+v", i, got, expected[i])
		}
	}
}

func TestFlushDuringUpload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		start := time.Now()
		var attempts []time.Duration
		s, err := NewFlushScheduler(FlushOptions{Flush: func() error {
			attempts = append(attempts, time.Since(start))
			if len(attempts) == 1 {
				<-gate
			}
			return nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		s.Notify(false)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		s.Notify(false)
		s.Notify(true)
		time.Sleep(150 * time.Millisecond)
		close(gate)
		synctest.Wait()
		time.Sleep(50 * time.Millisecond)
		synctest.Wait()
		if !slices.Equal(attempts, []time.Duration{5 * time.Second, 5200 * time.Millisecond}) {
			t.Fatal(attempts)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestCloseDuringUpload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		failures := make(chan error, 8)
		final := errors.New("final upload failed")
		count := 0
		s, err := NewFlushScheduler(FlushOptions{Flush: func() error {
			count++
			if count == 1 {
				<-gate
				return nil
			}
			return final
		}})
		if err != nil {
			t.Fatal(err)
		}
		s.Notify(true)
		time.Sleep(time.Second)
		synctest.Wait()
		go func() { failures <- s.Close() }()
		synctest.Wait()
		if len(failures) != 0 || count != 1 {
			t.Fatal("overlapping flushes")
		}
		for i := 1; i < cap(failures); i++ {
			go func() { failures <- s.Close() }()
		}
		close(gate)
		for range cap(failures) {
			if err := <-failures; !errors.Is(err, final) {
				t.Fatal(err)
			}
		}
		s.Notify(true)
		time.Sleep(time.Hour)
		if count != 2 {
			t.Fatal(count)
		}
	})
}
