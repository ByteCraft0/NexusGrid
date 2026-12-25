package controller

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/worker"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func BenchmarkEndToEndCountPrimes2M_LocalSequential(b *testing.B) {
	b.ReportAllocs()
	engine, err := NewDefaultLocalEngine()
	if err != nil {
		b.Fatalf("NewDefaultLocalEngine: %v", err)
	}
	spec := workloads.CountPrimesSpec{RangeStart: 1, RangeEnd: 2_000_000, ChunkSize: 250_000}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		job, _, err := engine.RunJob(context.Background(), RunJobRequest{
			Workload: workloads.CountPrimesV1,
			Input:    spec,
		})
		if err != nil || job.State != domain.JobStateCompleted {
			b.Fatalf("RunJob: state=%v err=%v", job, err)
		}
	}
}

func benchmarkDistributed2M(b *testing.B, numWorkers int) {
	b.Helper()
	b.ReportAllocs()

	cfg := config.DefaultControllerConfig()
	cfg.NoWorkRetryDelay = 10 * time.Millisecond
	srv, err := NewDefaultServer(cfg)
	if err != nil {
		b.Fatalf("NewDefaultServer: %v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatalf("Listen: %v", err)
	}
	if err := srv.StartWithListener(lis); err != nil {
		b.Fatalf("StartWithListener: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	reg, _ := workloads.NewDefaultRegistry()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	for i := 1; i <= numWorkers; i++ {
		wcfg := worker.DefaultConfig(domain.WorkerID(fmt.Sprintf("bw-%d", i)), 1)
		wcfg.ControllerAddr = srv.Addr()
		wcfg.ReconnectBackoff = 10 * time.Millisecond
		w, err := worker.New(wcfg, reg)
		if err != nil {
			b.Fatalf("worker.New: %v", err)
		}
		go func() { _ = w.Run(ctx) }()
	}

	conn, err := grpc.NewClient(srv.Addr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		b.Fatalf("grpc.NewClient: %v", err)
	}
	defer conn.Close()
	client := nexusv1.NewJobServiceClient(conn)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sub, err := client.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
			RequestId: fmt.Sprintf("bench-req-%d", i),
			Workload:  string(workloads.CountPrimesV1),
			ChunkSize: 250_000,
			Params: &nexusv1.SubmitJobRequest_CountPrimes{
				CountPrimes: &nexusv1.CountPrimesParams{RangeStart: 1, RangeEnd: 2_000_000},
			},
		})
		if err != nil {
			b.Fatalf("SubmitJob: %v", err)
		}
		for {
			resp, err := client.GetJob(ctx, &nexusv1.GetJobRequest{JobId: sub.GetJobId(), SummaryOnly: true})
			if err != nil {
				b.Fatalf("GetJob: %v", err)
			}
			if resp.GetState() == nexusv1.JobState_JOB_STATE_COMPLETED {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func BenchmarkEndToEndCountPrimes2M_1Worker(b *testing.B) {
	benchmarkDistributed2M(b, 1)
}

func BenchmarkEndToEndCountPrimes2M_2Workers(b *testing.B) {
	benchmarkDistributed2M(b, 2)
}

func BenchmarkEndToEndCountPrimes2M_4Workers(b *testing.B) {
	benchmarkDistributed2M(b, 4)
}
