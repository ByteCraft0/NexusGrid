package workloads

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
)

func TestIsPrime(t *testing.T) {
	cases := []struct {
		n    int64
		want bool
	}{
		{-5, false},
		{0, false},
		{1, false},
		{2, true},
		{3, true},
		{4, false},
		{5, true},
		{9, false},
		{25, false},
		{97, true},
		{100, false},
		{2147483647, true}, // 2^31 - 1 (Mersenne prime)
		{math.MaxInt64, false},
	}
	for _, tc := range cases {
		if got := IsPrime(tc.n); got != tc.want {
			t.Fatalf("IsPrime(%d) = %v, want %v", tc.n, got, tc.want)
		}
	}
}

func TestCountPrimesInRange(t *testing.T) {
	cases := []struct {
		name  string
		start int64
		end   int64
		want  int64
	}{
		{name: "single non-prime 1", start: 1, end: 1, want: 0},
		{name: "single prime 2", start: 2, end: 2, want: 1},
		{name: "1 to 10", start: 1, end: 10, want: 4},
		{name: "1 to 100", start: 1, end: 100, want: 25},
		{name: "1 to 1000", start: 1, end: 1000, want: 168},
		{name: "max int64 boundary", start: math.MaxInt64 - 5, end: math.MaxInt64, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CountPrimesInRange(context.Background(), tc.start, tc.end)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("CountPrimesInRange(%d, %d) = %d, want %d", tc.start, tc.end, got, tc.want)
			}
		})
	}

	if _, err := CountPrimesInRange(context.Background(), 0, 10); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for start=0, got %v", err)
	}
	if _, err := CountPrimesInRange(context.Background(), 10, 5); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for end<start, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CountPrimesInRange(ctx, 1, 100); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestCountPrimesPartitioning(t *testing.T) {
	w := NewCountPrimesWorkload(DefaultCountPrimesLimits())

	t.Run("exact division 1..100000 chunk 25000", func(t *testing.T) {
		tasks, err := w.Partition("job-1", CountPrimesSpec{RangeStart: 1, RangeEnd: 100000, ChunkSize: 25000})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(tasks) != 4 {
			t.Fatalf("expected 4 tasks, got %d", len(tasks))
		}
		expected := [][2]int64{
			{1, 25000},
			{25001, 50000},
			{50001, 75000},
			{75001, 100000},
		}
		for i, task := range tasks {
			in := task.Input.(CountPrimesTaskInput)
			if task.Ordinal != i+1 {
				t.Fatalf("task %d ordinal = %d, want %d", i, task.Ordinal, i+1)
			}
			if in.RangeStart != expected[i][0] || in.RangeEnd != expected[i][1] {
				t.Fatalf("task %d range = [%d, %d], want [%d, %d]", i, in.RangeStart, in.RangeEnd, expected[i][0], expected[i][1])
			}
		}
	})

	t.Run("uneven final chunk", func(t *testing.T) {
		tasks, err := w.Partition("job-2", CountPrimesSpec{RangeStart: 1, RangeEnd: 10, ChunkSize: 4})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(tasks) != 3 {
			t.Fatalf("expected 3 tasks, got %d", len(tasks))
		}
		last := tasks[2].Input.(CountPrimesTaskInput)
		if last.RangeStart != 9 || last.RangeEnd != 10 {
			t.Fatalf("last task = [%d, %d], want [9, 10]", last.RangeStart, last.RangeEnd)
		}
	})

	t.Run("single element range", func(t *testing.T) {
		tasks, err := w.Partition("job-3", CountPrimesSpec{RangeStart: 7, RangeEnd: 7, ChunkSize: 10})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(tasks) != 1 {
			t.Fatalf("expected 1 task, got %d", len(tasks))
		}
		in := tasks[0].Input.(CountPrimesTaskInput)
		if in.RangeStart != 7 || in.RangeEnd != 7 {
			t.Fatalf("task = [%d, %d], want [7, 7]", in.RangeStart, in.RangeEnd)
		}
	})

	t.Run("chunk larger than range", func(t *testing.T) {
		tasks, err := w.Partition("job-4", CountPrimesSpec{RangeStart: 5, RangeEnd: 12, ChunkSize: 100})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(tasks) != 1 {
			t.Fatalf("expected 1 task, got %d", len(tasks))
		}
		in := tasks[0].Input.(CountPrimesTaskInput)
		if in.RangeStart != 5 || in.RangeEnd != 12 {
			t.Fatalf("task = [%d, %d], want [5, 12]", in.RangeStart, in.RangeEnd)
		}
	})

	t.Run("max int64 overflow boundary", func(t *testing.T) {
		// Default limits reject astronomically large RangeEnd to bound O(sqrt(n)) trial division.
		start := int64(math.MaxInt64) - 4
		if _, err := w.Partition("job-5-default", CountPrimesSpec{RangeStart: start, RangeEnd: math.MaxInt64, ChunkSize: 2}); !errors.Is(err, ErrResourceLimitExceeded) {
			t.Fatalf("expected ErrResourceLimitExceeded under default MaxRangeEnd, got %v", err)
		}

		// With an explicitly raised MaxRangeEnd, partitioning handles math.MaxInt64 without overflow.
		highW := NewCountPrimesWorkload(CountPrimesLimits{
			MaxTasks:     100,
			MaxRangeSpan: 100,
			MaxRangeEnd:  math.MaxInt64,
		})
		tasks, err := highW.Partition("job-5", CountPrimesSpec{RangeStart: start, RangeEnd: math.MaxInt64, ChunkSize: 2})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(tasks) != 3 {
			t.Fatalf("expected 3 tasks, got %d", len(tasks))
		}
		last := tasks[2].Input.(CountPrimesTaskInput)
		if last.RangeStart != math.MaxInt64 || last.RangeEnd != math.MaxInt64 {
			t.Fatalf("last task = [%d, %d], want [%d, %d]", last.RangeStart, last.RangeEnd, int64(math.MaxInt64), int64(math.MaxInt64))
		}
	})

	t.Run("resource limit rejections", func(t *testing.T) {
		if _, err := w.Partition("job-6", CountPrimesSpec{RangeStart: 1, RangeEnd: 100000, ChunkSize: 1}); !errors.Is(err, ErrResourceLimitExceeded) {
			t.Fatalf("expected ErrResourceLimitExceeded for too many tasks, got %v", err)
		}
		if _, err := w.Partition("job-7", CountPrimesSpec{RangeStart: 1, RangeEnd: DefaultMaxRangeSpan + 1, ChunkSize: 50000}); !errors.Is(err, ErrResourceLimitExceeded) {
			t.Fatalf("expected ErrResourceLimitExceeded for excessive range span, got %v", err)
		}
	})

	t.Run("invalid partition inputs", func(t *testing.T) {
		if _, err := w.Partition("", CountPrimesSpec{RangeStart: 1, RangeEnd: 10, ChunkSize: 5}); !errors.Is(err, ErrInvalidWorkloadParams) {
			t.Fatalf("expected ErrInvalidWorkloadParams for empty job ID, got %v", err)
		}
		if _, err := w.Partition("job-8", CountPrimesSpec{RangeStart: 1, RangeEnd: 10, ChunkSize: 0}); !errors.Is(err, ErrInvalidWorkloadParams) {
			t.Fatalf("expected ErrInvalidWorkloadParams for zero chunk size, got %v", err)
		}
	})
}

func TestRegistryAndValidation(t *testing.T) {
	reg, err := NewDefaultRegistry()
	if err != nil {
		t.Fatalf("NewDefaultRegistry failed: %v", err)
	}

	ids := reg.List()
	if len(ids) != 1 || ids[0] != CountPrimesV1 {
		t.Fatalf("unexpected registered workloads: %v", ids)
	}

	h, err := reg.Lookup(CountPrimesV1)
	if err != nil {
		t.Fatalf("Lookup(%s) failed: %v", CountPrimesV1, err)
	}

	if err := reg.Register(h); !errors.Is(err, ErrDuplicateWorkload) {
		t.Fatalf("expected ErrDuplicateWorkload, got %v", err)
	}
	if _, err := reg.Lookup("unknown_workload"); !errors.Is(err, ErrUnsupportedWorkload) {
		t.Fatalf("expected ErrUnsupportedWorkload, got %v", err)
	}
	if err := reg.Register(nil); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for nil handler, got %v", err)
	}

	// Result validation and aggregation edge cases
	ti := CountPrimesTaskInput{RangeStart: 1, RangeEnd: 10}
	if err := h.ValidateResult(ti, CountPrimesResult{PrimeCount: -1}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("expected ErrInvalidResult for negative count, got %v", err)
	}
	if err := h.ValidateResult(ti, CountPrimesResult{PrimeCount: 11}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("expected ErrInvalidResult for count > range, got %v", err)
	}
	if err := h.ValidateResult(ti, CountPrimesResult{PrimeCount: 4}); err != nil {
		t.Fatalf("unexpected error for valid result: %v", err)
	}

	if _, err := h.Aggregate(nil); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("expected ErrInvalidResult for empty results, got %v", err)
	}
	if _, err := h.Aggregate([]domain.TaskResult{
		CountPrimesResult{PrimeCount: math.MaxInt64},
		CountPrimesResult{PrimeCount: 1},
	}); !errors.Is(err, ErrResultOverflow) {
		t.Fatalf("expected ErrResultOverflow, got %v", err)
	}
}

type stubWrongInput struct{}

func (stubWrongInput) WorkloadID() domain.WorkloadID { return "other" }
func (stubWrongInput) Clone() domain.WorkloadInput   { return stubWrongInput{} }

type stubWrongTaskInput struct{}

func (stubWrongTaskInput) WorkloadID() domain.WorkloadID { return "other" }
func (stubWrongTaskInput) Clone() domain.TaskInput       { return stubWrongTaskInput{} }

type stubWrongResult struct{}

func (stubWrongResult) WorkloadID() domain.WorkloadID      { return "other" }
func (stubWrongResult) Equal(other domain.TaskResult) bool { return false }
func (stubWrongResult) Clone() domain.TaskResult           { return stubWrongResult{} }

type stubHandler struct {
	id      domain.WorkloadID
	version string
}

func (s stubHandler) ID() domain.WorkloadID                    { return s.id }
func (s stubHandler) Version() string                          { return s.version }
func (s stubHandler) ValidateInput(domain.WorkloadInput) error { return nil }
func (s stubHandler) Partition(domain.JobID, domain.WorkloadInput) ([]PartitionedTask, error) {
	return nil, nil
}
func (s stubHandler) Execute(context.Context, domain.TaskInput) (domain.TaskResult, error) {
	return nil, nil
}
func (s stubHandler) ValidateResult(domain.TaskInput, domain.TaskResult) error { return nil }
func (s stubHandler) Aggregate([]domain.TaskResult) (domain.JobResult, error)  { return nil, nil }

type cancelAfterNChecksCtx struct {
	context.Context
	remaining int
}

func (c *cancelAfterNChecksCtx) Err() error {
	if c.remaining <= 0 {
		return context.Canceled
	}
	c.remaining--
	return nil
}

func TestCountPrimesWorkloadEdgeCases(t *testing.T) {
	if err := (CountPrimesLimits{MaxTasks: 0, MaxRangeSpan: 10, MaxRangeEnd: 100}).Validate(); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for MaxTasks=0, got %v", err)
	}
	if err := (CountPrimesLimits{MaxTasks: 10, MaxRangeSpan: 0, MaxRangeEnd: 100}).Validate(); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for MaxRangeSpan=0, got %v", err)
	}
	if err := (CountPrimesLimits{MaxTasks: 10, MaxRangeSpan: 10, MaxRangeEnd: 0}).Validate(); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for MaxRangeEnd=0, got %v", err)
	}

	// Deterministic cancellation inside isPrimeContext trial-division loop (n = 1,000,000,007 -> ~15,811 odd steps)
	ctxLoopCancel := &cancelAfterNChecksCtx{Context: context.Background(), remaining: 1}
	if _, err := CountPrimesInRange(ctxLoopCancel, 1000000007, 1000000007); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled inside trial division loop, got %v", err)
	}

	// Invalid limits on workload Execute
	badW := NewCountPrimesWorkload(CountPrimesLimits{MaxTasks: 0, MaxRangeSpan: 10, MaxRangeEnd: 10})
	if _, err := badW.Execute(context.Background(), CountPrimesTaskInput{RangeStart: 1, RangeEnd: 5}); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for invalid workload limits, got %v", err)
	}

	ti := CountPrimesTaskInput{RangeStart: 1, RangeEnd: 10}
	if ti.WorkloadID() != CountPrimesV1 {
		t.Fatalf("unexpected task input workload ID: %s", ti.WorkloadID())
	}
	if err := (CountPrimesTaskInput{RangeStart: 0, RangeEnd: 10}).Validate(); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams, got %v", err)
	}
	if err := (CountPrimesTaskInput{RangeStart: 10, RangeEnd: 5}).Validate(); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams, got %v", err)
	}

	if (CountPrimesResult{PrimeCount: 4}).Equal(stubWrongResult{}) {
		t.Fatal("expected Equal to return false for mismatched result type")
	}

	w := NewCountPrimesWorkload(CountPrimesLimits{MaxTasks: 10, MaxRangeSpan: 100, MaxRangeEnd: 100})
	if w.Limits().MaxTasks != 10 {
		t.Fatalf("unexpected limits: %+v", w.Limits())
	}
	if err := w.ValidateInput(stubWrongInput{}); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams, got %v", err)
	}
	if err := w.ValidateInput(CountPrimesSpec{RangeStart: 1, RangeEnd: 10, ChunkSize: 5}); err != nil {
		t.Fatalf("unexpected ValidateInput error: %v", err)
	}

	if _, err := w.Partition("j", stubWrongInput{}); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for wrong partition input, got %v", err)
	}
	if _, err := w.Execute(context.Background(), stubWrongTaskInput{}); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams, got %v", err)
	}
	if _, err := w.Execute(context.Background(), CountPrimesTaskInput{RangeStart: 0, RangeEnd: 10}); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams, got %v", err)
	}
	if _, err := w.Execute(context.Background(), CountPrimesTaskInput{RangeStart: 1, RangeEnd: 101}); !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded for MaxRangeEnd, got %v", err)
	}
	if _, err := NewCountPrimesWorkload(CountPrimesLimits{MaxTasks: 10, MaxRangeSpan: 50, MaxRangeEnd: 200}).Execute(context.Background(), CountPrimesTaskInput{RangeStart: 1, RangeEnd: 100}); !errors.Is(err, ErrResourceLimitExceeded) {
		t.Fatalf("expected ErrResourceLimitExceeded for MaxRangeSpan, got %v", err)
	}
	res, err := w.Execute(context.Background(), ti)
	if err != nil || res.(CountPrimesResult).PrimeCount != 4 {
		t.Fatalf("unexpected Execute result=%v err=%v", res, err)
	}

	if err := w.ValidateResult(stubWrongTaskInput{}, CountPrimesResult{PrimeCount: 4}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("expected ErrInvalidResult, got %v", err)
	}
	if err := w.ValidateResult(CountPrimesTaskInput{RangeStart: 0, RangeEnd: 10}, CountPrimesResult{PrimeCount: 4}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("expected ErrInvalidResult, got %v", err)
	}
	if err := w.ValidateResult(ti, stubWrongResult{}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("expected ErrInvalidResult, got %v", err)
	}

	if _, err := w.Aggregate([]domain.TaskResult{stubWrongResult{}}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("expected ErrInvalidResult, got %v", err)
	}
	if _, err := w.Aggregate([]domain.TaskResult{CountPrimesResult{PrimeCount: -1}}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("expected ErrInvalidResult, got %v", err)
	}

	reg := NewRegistry()
	if err := reg.Register(stubHandler{id: "", version: "v1"}); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for empty ID, got %v", err)
	}
	if err := reg.Register(stubHandler{id: "b_work", version: ""}); !errors.Is(err, ErrInvalidWorkloadParams) {
		t.Fatalf("expected ErrInvalidWorkloadParams for empty version, got %v", err)
	}
	_ = reg.Register(stubHandler{id: "b_work", version: "v1"})
	_ = reg.Register(stubHandler{id: "a_work", version: "v1"})
	list := reg.List()
	if len(list) != 2 || list[0] != "a_work" || list[1] != "b_work" {
		t.Fatalf("unexpected sorted list: %v", list)
	}
}

func BenchmarkCountPrimesInRange_100k(b *testing.B) {
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		count, err := CountPrimesInRange(ctx, 1, 100000)
		if err != nil {
			b.Fatal(err)
		}
		if count != 9592 {
			b.Fatalf("unexpected count: %d", count)
		}
	}
}

func BenchmarkPartitionCountPrimes(b *testing.B) {
	w := NewCountPrimesWorkload(DefaultCountPrimesLimits())
	spec := CountPrimesSpec{RangeStart: 1, RangeEnd: 100000, ChunkSize: 25000}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tasks, err := w.Partition("job-bench", spec)
		if err != nil {
			b.Fatal(err)
		}
		if len(tasks) != 4 {
			b.Fatalf("unexpected task count: %d", len(tasks))
		}
	}
}
