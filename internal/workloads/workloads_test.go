package workloads

import (
	"errors"
	"testing"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
)

func TestValidateWorkload(t *testing.T) {
	if err := ValidateWorkload(CountPrimesV1); err != nil {
		t.Fatalf("expected count_primes_v1 to be valid, got: %v", err)
	}

	rejected := []domain.WorkloadID{
		"",
		"shell",
		"bash",
		"exec",
		"python_script",
		"arbitrary_binary",
	}
	for _, id := range rejected {
		err := ValidateWorkload(id)
		if !errors.Is(err, ErrUnsupportedWorkload) {
			t.Fatalf("workload %q: expected ErrUnsupportedWorkload, got %v", id, err)
		}
	}
}

func TestCountPrimesSpecValidate(t *testing.T) {
	valid := CountPrimesSpec{
		RangeStart: 1,
		RangeEnd:   100000,
		ChunkSize:  25000,
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid spec, got: %v", err)
	}

	invalid := []struct {
		name string
		spec CountPrimesSpec
	}{
		{
			name: "zero range start",
			spec: CountPrimesSpec{RangeStart: 0, RangeEnd: 100, ChunkSize: 10},
		},
		{
			name: "negative range start",
			spec: CountPrimesSpec{RangeStart: -5, RangeEnd: 100, ChunkSize: 10},
		},
		{
			name: "range end before range start",
			spec: CountPrimesSpec{RangeStart: 50, RangeEnd: 10, ChunkSize: 10},
		},
		{
			name: "zero chunk size",
			spec: CountPrimesSpec{RangeStart: 1, RangeEnd: 100, ChunkSize: 0},
		},
		{
			name: "negative chunk size",
			spec: CountPrimesSpec{RangeStart: 1, RangeEnd: 100, ChunkSize: -1},
		},
	}

	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.spec.Validate()
			if !errors.Is(err, ErrInvalidWorkloadParams) {
				t.Fatalf("expected ErrInvalidWorkloadParams, got %v", err)
			}
		})
	}
}
