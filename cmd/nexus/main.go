package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/controller"
	"github.com/ByteCraft0/NexusGrid/internal/domain"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"github.com/ByteCraft0/NexusGrid/internal/workloads"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	os.Exit(runNexus(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func runNexus(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "run-local":
			return runLocalCommand(ctx, args[1:], stdout, stderr)
		case "submit":
			return runSubmitCommand(ctx, args[1:], stdout, stderr)
		case "get":
			return runGetCommand(ctx, args[1:], stdout, stderr)
		case "cancel":
			return runCancelCommand(ctx, args[1:], stdout, stderr)
		case "list", "jobs":
			return runListJobsCommand(ctx, args[1:], stdout, stderr)
		case "status":
			return runStatusCommand(ctx, args[1:], stdout, stderr)
		case "workers":
			return runWorkersCommand(ctx, args[1:], stdout, stderr)
		case "cluster":
			return runClusterCommand(ctx, args[1:], stdout, stderr)
		case "events":
			return runEventsCommand(ctx, args[1:], stdout, stderr)
		case "cert":
			return runCertCommand(args[1:], stdout, stderr)
		}
	}

	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintf(stdout, "NexusGrid nexus %s\n", buildinfo.Version)
		fmt.Fprintln(stdout, "Usage:")
		fmt.Fprintln(stdout, "  nexus --version")
		fmt.Fprintln(stdout, "  nexus --help")
		fmt.Fprintln(stdout, "  nexus run-local --workload <id> --start <int64> --end <int64> --chunk-size <int64>")
		fmt.Fprintln(stdout, "  nexus submit --controller <addr> --workload <id> --start <int64> --end <int64> --chunk-size <int64> [--wait]")
		fmt.Fprintln(stdout, "  nexus get --controller <addr> --job-id <id> [--wait] [--json] [--show-attempts]")
		fmt.Fprintln(stdout, "  nexus list --controller <addr> [--state <state>] [--search <q>] [--page-size 20] [--offset 0] [--json]")
		fmt.Fprintln(stdout, "  nexus cancel --controller <addr> --job-id <id> [--reason <text>]")
		fmt.Fprintln(stdout, "  nexus status --controller <addr> [--json]")
		fmt.Fprintln(stdout, "  nexus workers --controller <addr> [--worker-id <id>] [--activity <state>] [--json]")
		fmt.Fprintln(stdout, "  nexus cluster --controller <addr> [--json]")
		fmt.Fprintln(stdout, "  nexus events --controller <addr> [--cluster] [--severity <sev>] [--json]")
		fmt.Fprintln(stdout, "  nexus cert <init-ca|issue-controller|issue-worker|issue-client|issue-observer|inspect> ...")
		return 0
	}

	return buildinfo.Run("nexus", args, stdout, stderr)
}

func runLocalCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runLocalWithEngine(ctx, args, stdout, stderr, controller.NewDefaultLocalEngine)
}

func runLocalWithEngine(ctx context.Context, args []string, stdout, stderr io.Writer, newEngine func() (*controller.LocalEngine, error)) int {
	fs := flag.NewFlagSet("run-local", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		workloadFlag  string
		startFlag     int64
		endFlag       int64
		chunkSizeFlag int64
	)

	fs.StringVar(&workloadFlag, "workload", string(workloads.CountPrimesV1), "Approved typed workload identifier")
	fs.Int64Var(&startFlag, "start", 0, "Inclusive range start (>= 1)")
	fs.Int64Var(&endFlag, "end", 0, "Inclusive range end (>= start)")
	fs.Int64Var(&chunkSizeFlag, "chunk-size", 0, "Task partition chunk size (> 0)")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "run-local: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}

	workloadID := domain.WorkloadID(workloadFlag)
	if err := workloads.ValidateWorkload(workloadID); err != nil {
		fmt.Fprintf(stderr, "run-local: invalid workload: %v\n", err)
		return 2
	}

	spec := workloads.CountPrimesSpec{
		RangeStart: startFlag,
		RangeEnd:   endFlag,
		ChunkSize:  chunkSizeFlag,
	}

	engine, err := newEngine()
	if err != nil {
		fmt.Fprintf(stderr, "run-local: failed to initialize local engine: %v\n", err)
		return 1
	}

	job, tasks, err := engine.RunJob(ctx, controller.RunJobRequest{
		Workload: workloadID,
		Input:    spec,
	})
	if err != nil {
		fmt.Fprintf(stderr, "run-local: execution failed: %v\n", err)
		return 1
	}

	jobResult, ok := job.Result.(workloads.CountPrimesJobResult)
	if !ok {
		fmt.Fprintln(stderr, "run-local: unexpected job result type")
		return 1
	}

	fmt.Fprintln(stdout, "NexusGrid Local Execution (local-only; controller/worker network runtime not implemented)")
	fmt.Fprintf(stdout, "Job ID: %s\n", job.ID)
	fmt.Fprintf(stdout, "Workload: %s (%s)\n", job.Workload, job.WorkloadVersion)
	fmt.Fprintf(stdout, "Validated Range: %d..%d (chunk size %d)\n", spec.RangeStart, spec.RangeEnd, spec.ChunkSize)
	fmt.Fprintf(stdout, "Generated Tasks: %d\n", len(tasks))
	for _, t := range tasks {
		in, okIn := t.Input.(workloads.CountPrimesTaskInput)
		res, okRes := t.Result.(workloads.CountPrimesResult)
		if !okIn || !okRes {
			fmt.Fprintf(stderr, "run-local: unexpected task payload on task %s\n", t.ID)
			return 1
		}
		fmt.Fprintf(stdout, "  Task %d (%s): range %d..%d -> primes=%d [%s]\n",
			t.Ordinal, t.ID, in.RangeStart, in.RangeEnd, res.PrimeCount, t.State)
	}
	fmt.Fprintf(stdout, "Final Aggregated Result: %d\n", jobResult.PrimeCount)
	fmt.Fprintf(stdout, "Final Job Status: %s\n", job.State)
	return 0
}

func runSubmitCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("submit", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		controllerAddr string
		requestID      string
		workloadFlag   string
		startFlag      int64
		endFlag        int64
		chunkSizeFlag  int64
		waitFlag       bool
		waitTimeout    time.Duration
		tlsCfg         security.TLSConfig
	)

	fs.StringVar(&controllerAddr, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.StringVar(&requestID, "request-id", "", "Optional idempotency request key (auto-generated if omitted)")
	fs.StringVar(&workloadFlag, "workload", string(workloads.CountPrimesV1), "Approved typed workload identifier")
	fs.Int64Var(&startFlag, "start", 0, "Inclusive range start (>= 1)")
	fs.Int64Var(&endFlag, "end", 0, "Inclusive range end (>= start)")
	fs.Int64Var(&chunkSizeFlag, "chunk-size", 0, "Task partition chunk size (> 0)")
	fs.BoolVar(&waitFlag, "wait", false, "Wait for job completion up to --wait-timeout")
	fs.DurationVar(&waitTimeout, "wait-timeout", 60*time.Second, "Maximum duration to wait when --wait is set")
	registerTLSFlags(fs, &tlsCfg)

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "submit: unexpected positional arguments: %v\n", fs.Args())
		return 2
	}
	if err := validateClientAddrAndTLS(controllerAddr, tlsCfg); err != nil {
		fmt.Fprintf(stderr, "submit: %v\n", err)
		return 2
	}

	workloadID := domain.WorkloadID(workloadFlag)
	if err := workloads.ValidateWorkload(workloadID); err != nil {
		fmt.Fprintf(stderr, "submit: invalid workload: %v\n", err)
		return 2
	}
	spec := workloads.CountPrimesSpec{
		RangeStart: startFlag,
		RangeEnd:   endFlag,
		ChunkSize:  chunkSizeFlag,
	}
	if err := spec.Validate(); err != nil {
		fmt.Fprintf(stderr, "submit: invalid parameters: %v\n", err)
		return 2
	}

	if requestID == "" {
		requestID = generateRequestID()
	}

	client, conn, err := dialJobService(controllerAddr, tlsCfg)
	if err != nil {
		fmt.Fprintf(stderr, "submit: failed to connect to controller: %v\n", err)
		return 1
	}
	defer conn.Close()

	callCtx, cancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
	resp, err := client.SubmitJob(callCtx, &nexusv1.SubmitJobRequest{
		RequestId: requestID,
		Workload:  string(workloadID),
		ChunkSize: chunkSizeFlag,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{
				RangeStart: startFlag,
				RangeEnd:   endFlag,
			},
		},
	})
	cancel()
	if err != nil {
		fmt.Fprintf(stderr, "submit: RPC failed: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Job ID: %s\n", resp.GetJobId())
	fmt.Fprintf(stdout, "Request ID: %s\n", requestID)
	fmt.Fprintf(stdout, "Workload: %s\n", workloadID)
	fmt.Fprintf(stdout, "State: %s\n", resp.GetState())
	if resp.GetDeduplicated() {
		fmt.Fprintln(stdout, "Deduplicated: true")
	}

	if !waitFlag {
		return 0
	}

	return waitAndPrintJob(ctx, client, resp.GetJobId(), waitTimeout, stdout, stderr)
}

func runGetCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("get", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		controllerAddr string
		jobID          string
		waitFlag       bool
		waitTimeout    time.Duration
		jsonFlag       bool
		showAttempts   bool
		tlsCfg         security.TLSConfig
	)
	fs.StringVar(&controllerAddr, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.StringVar(&jobID, "job-id", "", "Job ID to inspect")
	fs.BoolVar(&waitFlag, "wait", false, "Wait for job completion up to --wait-timeout")
	fs.DurationVar(&waitTimeout, "wait-timeout", 60*time.Second, "Maximum duration to wait when --wait is set")
	fs.BoolVar(&jsonFlag, "json", false, "Emit JSON output")
	fs.BoolVar(&showAttempts, "show-attempts", false, "Include per-task attempt history in output")
	registerTLSFlags(fs, &tlsCfg)

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 || jobID == "" {
		fmt.Fprintln(stderr, "get: --job-id is required")
		return 2
	}
	if err := validateClientAddrAndTLS(controllerAddr, tlsCfg); err != nil {
		fmt.Fprintf(stderr, "get: %v\n", err)
		return 2
	}

	client, conn, err := dialJobService(controllerAddr, tlsCfg)
	if err != nil {
		fmt.Fprintf(stderr, "get: failed to connect to controller: %v\n", err)
		return 1
	}
	defer conn.Close()

	if waitFlag {
		return waitAndPrintJob(ctx, client, jobID, waitTimeout, stdout, stderr)
	}

	callCtx, cancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
	resp, err := client.GetJob(callCtx, &nexusv1.GetJobRequest{JobId: jobID})
	cancel()
	if err != nil {
		fmt.Fprintf(stderr, "get: RPC failed: %v\n", err)
		return 1
	}
	if jsonFlag {
		if err := printProtoJSON(stdout, resp); err != nil {
			fmt.Fprintf(stderr, "get: failed to encode JSON: %v\n", err)
			return 1
		}
		return 0
	}
	printGetJobResponse(stdout, resp)
	if showAttempts {
		for _, t := range resp.GetTasks() {
			for _, a := range t.GetAttempts() {
				fmt.Fprintf(stdout, "    Attempt %s (#%d): worker=%s state=%s\n",
					a.GetAttemptId(), a.GetAttemptNumber(), a.GetWorkerId(), a.GetState())
			}
		}
	}
	return 0
}

func runCancelCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cancel", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		controllerAddr string
		jobID          string
		reason         string
		tlsCfg         security.TLSConfig
	)
	fs.StringVar(&controllerAddr, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.StringVar(&jobID, "job-id", "", "Job ID to cancel")
	fs.StringVar(&reason, "reason", "cancelled via nexus CLI", "Cancellation reason")
	registerTLSFlags(fs, &tlsCfg)

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 || jobID == "" {
		fmt.Fprintln(stderr, "cancel: --job-id is required")
		return 2
	}
	if err := validateClientAddrAndTLS(controllerAddr, tlsCfg); err != nil {
		fmt.Fprintf(stderr, "cancel: %v\n", err)
		return 2
	}

	client, conn, err := dialJobService(controllerAddr, tlsCfg)
	if err != nil {
		fmt.Fprintf(stderr, "cancel: failed to connect to controller: %v\n", err)
		return 1
	}
	defer conn.Close()

	callCtx, cancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
	resp, err := client.CancelJob(callCtx, &nexusv1.CancelJobRequest{
		JobId:  jobID,
		Reason: reason,
	})
	cancel()
	if err != nil {
		fmt.Fprintf(stderr, "cancel: RPC failed: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Job ID: %s\n", resp.GetJobId())
	fmt.Fprintf(stdout, "State: %s\n", resp.GetState())
	return 0
}

func waitAndPrintJob(ctx context.Context, client nexusv1.JobServiceClient, jobID string, timeout time.Duration, stdout, stderr io.Writer) int {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		callCtx, cancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
		resp, err := client.GetJob(callCtx, &nexusv1.GetJobRequest{JobId: jobID, SummaryOnly: true})
		cancel()
		if err != nil {
			fmt.Fprintf(stderr, "get: RPC failed: %v\n", err)
			return 1
		}

		state := resp.GetState()
		if state == nexusv1.JobState_JOB_STATE_COMPLETED ||
			state == nexusv1.JobState_JOB_STATE_FAILED ||
			state == nexusv1.JobState_JOB_STATE_CANCELLED {
			detailCtx, detailCancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
			if detailResp, detailErr := client.GetJob(detailCtx, &nexusv1.GetJobRequest{JobId: jobID}); detailErr == nil {
				resp = detailResp
			}
			detailCancel()
			printGetJobResponse(stdout, resp)
			if state == nexusv1.JobState_JOB_STATE_FAILED || state == nexusv1.JobState_JOB_STATE_CANCELLED {
				return 1
			}
			return 0
		}

		if time.Now().After(deadline) {
			detailCtx, detailCancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
			if detailResp, detailErr := client.GetJob(detailCtx, &nexusv1.GetJobRequest{JobId: jobID}); detailErr == nil {
				resp = detailResp
			}
			detailCancel()
			printGetJobResponse(stdout, resp)
			fmt.Fprintf(stderr, "timed out waiting for job %s after %s\n", jobID, timeout)
			return 1
		}

		timer := time.NewTimer(200 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return 1
		case <-timer.C:
		}
	}
}

func printGetJobResponse(stdout io.Writer, resp *nexusv1.GetJobResponse) {
	fmt.Fprintf(stdout, "Job ID: %s\n", resp.GetJobId())
	fmt.Fprintf(stdout, "Workload: %s\n", resp.GetWorkload())
	fmt.Fprintf(stdout, "State: %s\n", resp.GetState())
	if p := resp.GetProgress(); p != nil {
		fmt.Fprintf(stdout, "Progress: total=%d pending=%d leased=%d completed=%d failed=%d cancelled=%d retrying=%d attempts=%d\n",
			p.GetTotalTasks(), p.GetPendingTasks(), p.GetLeasedTasks(),
			p.GetCompletedTasks(), p.GetFailedTasks(), p.GetCancelledTasks(),
			p.GetRetryingTasks(), p.GetTotalAttempts())
	}
	for _, t := range resp.GetTasks() {
		if t.GetAttemptCount() > 1 || t.GetRetryReadyAt() != nil || t.GetLastFailure() != nil || t.GetState() == nexusv1.TaskState_TASK_STATE_LEASED || t.GetState() == nexusv1.TaskState_TASK_STATE_FAILED {
			fmt.Fprintf(stdout, "  Task %s: state=%s attempts=%d", t.GetTaskId(), t.GetState(), t.GetAttemptCount())
			if t.GetCurrentAttemptId() != "" {
				fmt.Fprintf(stdout, " attempt=%s", t.GetCurrentAttemptId())
			}
			if t.GetWorkerId() != "" {
				fmt.Fprintf(stdout, " worker=%s session=%s", t.GetWorkerId(), t.GetSessionId())
			}
			if t.GetRetryReadyAt() != nil {
				fmt.Fprintf(stdout, " retry_ready_at=%s", t.GetRetryReadyAt().AsTime().Format(time.RFC3339))
			}
			if lf := t.GetLastFailure(); lf != nil {
				fmt.Fprintf(stdout, " last_failure=[%s:%s]", lf.GetCode(), lf.GetMessage())
			}
			fmt.Fprintln(stdout)
		}
	}
	if res := resp.GetResult(); res != nil && res.GetCountPrimes() != nil {
		fmt.Fprintf(stdout, "Final Aggregated Result: %d\n", res.GetCountPrimes().GetPrimeCount())
	}
	if fail := resp.GetFailure(); fail != nil {
		fmt.Fprintf(stdout, "Failure: [%s] %s\n", fail.GetCode(), fail.GetMessage())
	}
}

func registerTLSFlags(fs *flag.FlagSet, tlsCfg *security.TLSConfig) {
	fs.StringVar(&tlsCfg.CAFile, "tls-ca", os.Getenv("NEXUSGRID_TLS_CA"), "Path to CA certificate bundle")
	fs.StringVar(&tlsCfg.CertFile, "tls-cert", os.Getenv("NEXUSGRID_TLS_CERT"), "Path to client TLS certificate")
	fs.StringVar(&tlsCfg.KeyFile, "tls-key", os.Getenv("NEXUSGRID_TLS_KEY"), "Path to client TLS private key")
	fs.StringVar(&tlsCfg.ServerName, "server-name", os.Getenv("NEXUSGRID_TLS_SERVER_NAME"), "Expected TLS server name for controller certificate verification")
}

func validateClientAddrAndTLS(addr string, tlsCfg security.TLSConfig) error {
	if tlsCfg.HasAnyPath() {
		if err := config.ValidateRemoteAddr(addr); err != nil {
			return fmt.Errorf("invalid controller address: %w", err)
		}
		if err := tlsCfg.ValidateComplete(); err != nil {
			return fmt.Errorf("invalid TLS configuration: %w", err)
		}
		if _, _, err := security.LoadClientTLSConfig(tlsCfg, security.RoleClient, ""); err != nil {
			return fmt.Errorf("invalid client TLS credentials: %w", err)
		}
		return nil
	}
	if err := config.ValidateLoopbackAddr(addr); err != nil {
		return fmt.Errorf("invalid controller address: %w (remote controller requires mTLS)", err)
	}
	return nil
}

func dialJobService(addr string, tlsCfg security.TLSConfig) (nexusv1.JobServiceClient, *grpc.ClientConn, error) {
	var creds credentials.TransportCredentials
	if tlsCfg.HasAnyPath() {
		loaded, _, err := security.LoadClientTLSConfig(tlsCfg, security.RoleClient, "")
		if err != nil {
			return nil, nil, err
		}
		creds = credentials.NewTLS(loaded)
	} else {
		if err := config.ValidateLoopbackAddr(addr); err != nil {
			return nil, nil, err
		}
		creds = insecure.NewCredentials()
	}
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(creds),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(config.DefaultMaxMessageSize),
			grpc.MaxCallSendMsgSize(config.DefaultMaxMessageSize),
		),
	)
	if err != nil {
		return nil, nil, err
	}
	return nexusv1.NewJobServiceClient(conn), conn, nil
}

func generateRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("req-%d", time.Now().UnixNano())
	}
	return "req-" + hex.EncodeToString(b[:])
}
