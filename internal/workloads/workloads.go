package workloads

import (
	"errors"
	"fmt"

	"github.com/ByteCraft0/NexusGrid/internal/domain"
)

// CountPrimesV1 is the initial typed workload identifier for prime counting.
const CountPrimesV1 domain.WorkloadID = "count_primes_v1"

var (
	// ErrUnsupportedWorkload is returned when a workload is unknown or not permitted
	// (such as arbitrary shell commands, scripts, or uploaded executables).
	ErrUnsupportedWorkload = errors.New("unsupported workload")

	// ErrInvalidWorkloadParams is returned when typed workload parameters fail boundary validation.
	ErrInvalidWorkloadParams = errors.New("invalid workload parameters")
)

// IsSupported reports whether the workload identifier is an explicitly registered typed workload.
func IsSupported(id domain.WorkloadID) bool {
	return id == CountPrimesV1
}

// ValidateWorkload verifies that the workload identifier is supported.
func ValidateWorkload(id domain.WorkloadID) error {
	if !IsSupported(id) {
		return fmt.Errorf("%w: %q (arbitrary commands, scripts, and executables are not permitted)", ErrUnsupportedWorkload, id)
	}
	return nil
}

// CountPrimesSpec defines the typed input parameters and partitioning chunk size for count_primes_v1.
type CountPrimesSpec struct {
	RangeStart int64
	RangeEnd   int64
	ChunkSize  int64
}

// Validate checks that the inclusive numerical range and chunk size are within valid boundaries.
func (s CountPrimesSpec) Validate() error {
	if s.RangeStart < 1 {
		return fmt.Errorf("%w: range_start (%d) must be >= 1", ErrInvalidWorkloadParams, s.RangeStart)
	}
	if s.RangeEnd < s.RangeStart {
		return fmt.Errorf("%w: range_end (%d) must be >= range_start (%d)", ErrInvalidWorkloadParams, s.RangeEnd, s.RangeStart)
	}
	if s.ChunkSize <= 0 {
		return fmt.Errorf("%w: chunk_size (%d) must be > 0", ErrInvalidWorkloadParams, s.ChunkSize)
	}
	return nil
}
