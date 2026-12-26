package store_test

import (
	"testing"

	"github.com/ByteCraft0/NexusGrid/internal/store"
	"github.com/ByteCraft0/NexusGrid/internal/store/storetest"
)

func TestMemoryStoreContractSuite(t *testing.T) {
	storetest.RunDistributedStoreContractSuite(t, func(t *testing.T, limits store.StoreLimits) store.DistributedStore {
		t.Helper()
		return store.NewMemoryStoreWithLimits(limits)
	})
}
