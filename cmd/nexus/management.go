package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"github.com/ByteCraft0/NexusGrid/internal/config"
	"github.com/ByteCraft0/NexusGrid/internal/security"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func dialManagementService(addr string, tlsCfg security.TLSConfig, role security.Role) (nexusv1.ManagementServiceClient, *grpc.ClientConn, error) {
	var creds credentials.TransportCredentials
	if tlsCfg.HasAnyPath() {
		if err := config.ValidateRemoteAddr(addr); err != nil {
			return nil, nil, fmt.Errorf("invalid controller address: %w", err)
		}
		if err := tlsCfg.ValidateComplete(); err != nil {
			return nil, nil, fmt.Errorf("invalid TLS configuration: %w", err)
		}
		loaded, _, err := security.LoadClientTLSConfig(tlsCfg, role, "")
		if err != nil {
			return nil, nil, err
		}
		creds = credentials.NewTLS(loaded)
	} else {
		if err := config.ValidateLoopbackAddr(addr); err != nil {
			return nil, nil, fmt.Errorf("invalid controller address: %w (remote controller requires mTLS)", err)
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
	return nexusv1.NewManagementServiceClient(conn), conn, nil
}

func printProtoJSON(stdout io.Writer, msg proto.Message) error {
	b, err := protojson.MarshalOptions{
		Multiline:       true,
		Indent:          "  ",
		EmitUnpopulated: false,
	}.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, string(b))
	return err
}

func runListJobsCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		addrFlag     string
		searchFlag   string
		stateFlag    string
		pageSizeFlag int
		offsetFlag   int
		jsonFlag     bool
		tlsCfg       security.TLSConfig
	)
	fs.StringVar(&addrFlag, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.StringVar(&searchFlag, "search", "", "Filter by job ID, request ID, or workload")
	fs.StringVar(&stateFlag, "state", "", "Filter by job state (pending, running, completed, failed, cancelled)")
	fs.IntVar(&pageSizeFlag, "page-size", 20, "Maximum jobs per page (1..100)")
	fs.IntVar(&offsetFlag, "offset", 0, "Pagination offset")
	fs.BoolVar(&jsonFlag, "json", false, "Emit JSON output")
	registerTLSFlags(fs, &tlsCfg)

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if err := validateClientAddrAndTLS(addrFlag, tlsCfg); err != nil {
		fmt.Fprintf(stderr, "list: %v\n", err)
		return 2
	}

	stFilter, err := parseCLIJobState(stateFlag)
	if err != nil {
		fmt.Fprintf(stderr, "list: %v\n", err)
		return 2
	}

	client, conn, err := dialJobService(addrFlag, tlsCfg)
	if err != nil {
		fmt.Fprintf(stderr, "list: failed to dial controller: %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
	defer cancel()
	resp, err := client.ListJobs(callCtx, &nexusv1.ListJobsRequest{
		Search:      searchFlag,
		StateFilter: stFilter,
		PageSize:    int32(pageSizeFlag),
		Offset:      int32(offsetFlag),
	})
	if err != nil {
		fmt.Fprintf(stderr, "list: RPC failed: %v\n", err)
		return 1
	}

	if jsonFlag {
		if err := printProtoJSON(stdout, resp); err != nil {
			fmt.Fprintf(stderr, "list: failed to encode JSON: %v\n", err)
			return 1
		}
		return 0
	}

	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "JOB_ID\tWORKLOAD\tSTATE\tTASKS\tATTEMPTS\tRESULT")
	for _, j := range resp.GetJobs() {
		resStr := "-"
		if r := j.GetResult(); r != nil && r.GetCountPrimes() != nil {
			resStr = fmt.Sprintf("%d primes", r.GetCountPrimes().GetPrimeCount())
		} else if f := j.GetFailure(); f != nil {
			resStr = f.GetCode().String()
		}
		p := j.GetProgress()
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d/%d\t%d\t%s\n",
			j.GetJobId(), j.GetWorkload(), j.GetState().String(),
			p.GetCompletedTasks(), p.GetTotalTasks(), p.GetTotalAttempts(), resStr)
	}
	_ = tw.Flush()
	fmt.Fprintf(stdout, "Total: %d | NextOffset: %d | HasMore: %v\n", resp.GetTotalCount(), resp.GetNextOffset(), resp.GetHasMore())
	return 0
}

func runStatusCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		addrFlag string
		roleFlag string
		jsonFlag bool
		tlsCfg   security.TLSConfig
	)
	fs.StringVar(&addrFlag, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.StringVar(&roleFlag, "role", "client", "Certificate role (client or observer)")
	fs.BoolVar(&jsonFlag, "json", false, "Emit JSON output")
	registerTLSFlags(fs, &tlsCfg)

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	role := security.RoleClient
	if strings.EqualFold(roleFlag, "observer") {
		role = security.RoleObserver
	}

	mgmt, conn, err := dialManagementService(addrFlag, tlsCfg, role)
	if err != nil {
		fmt.Fprintf(stderr, "status: %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
	defer cancel()
	resp, err := mgmt.GetControllerInfo(callCtx, &nexusv1.GetControllerInfoRequest{})
	if err != nil {
		fmt.Fprintf(stderr, "status: RPC failed: %v\n", err)
		return 1
	}

	if jsonFlag {
		if err := printProtoJSON(stdout, resp); err != nil {
			fmt.Fprintf(stderr, "status: failed to encode JSON: %v\n", err)
			return 1
		}
		return 0
	}

	fmt.Fprintf(stdout, "Available:       %v\n", resp.GetAvailable())
	fmt.Fprintf(stdout, "Version:         %s (%s)\n", resp.GetBuildVersion(), resp.GetProtocolVersion())
	fmt.Fprintf(stdout, "Store:           %s (schema v%d, epoch %d)\n", resp.GetStoreBackend(), resp.GetSchemaVersion(), resp.GetAuthorityEpoch())
	fmt.Fprintf(stdout, "Security Mode:   %s %s\n", resp.GetSecurityMode(), resp.GetNegotiatedTlsVersion())
	fmt.Fprintf(stdout, "Principal:       %s (%s)\n", resp.GetCallerPrincipal(), resp.GetCallerUri())
	fmt.Fprintf(stdout, "Scopes:          %s\n", strings.Join(resp.GetAuthorizedScopes(), ", "))
	return 0
}

func runWorkersCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("workers", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		addrFlag        string
		workerIDFlag    string
		principalIDFlag string
		searchFlag      string
		activityFlag    string
		pageSizeFlag    int
		offsetFlag      int
		jsonFlag        bool
		tlsCfg          security.TLSConfig
	)
	fs.StringVar(&addrFlag, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.StringVar(&workerIDFlag, "worker-id", "", "Inspect a single worker by ID")
	fs.StringVar(&principalIDFlag, "principal-id", "", "Optional worker principal ID for GetWorker")
	fs.StringVar(&searchFlag, "search", "", "Filter by worker ID, principal, or session ID")
	fs.StringVar(&activityFlag, "activity", "", "Filter by activity state (busy, idle, expired, unavailable)")
	fs.IntVar(&pageSizeFlag, "page-size", 50, "Maximum workers per page (1..100)")
	fs.IntVar(&offsetFlag, "offset", 0, "Pagination offset")
	fs.BoolVar(&jsonFlag, "json", false, "Emit JSON output")
	registerTLSFlags(fs, &tlsCfg)

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	mgmt, conn, err := dialManagementService(addrFlag, tlsCfg, security.RoleObserver)
	if err != nil {
		fmt.Fprintf(stderr, "workers: %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
	defer cancel()

	if workerIDFlag != "" {
		resp, err := mgmt.GetWorker(callCtx, &nexusv1.GetWorkerRequest{
			WorkerId:    workerIDFlag,
			PrincipalId: principalIDFlag,
		})
		if err != nil {
			fmt.Fprintf(stderr, "workers: GetWorker failed: %v\n", err)
			return 1
		}
		if jsonFlag {
			_ = printProtoJSON(stdout, resp)
			return 0
		}
		w := resp.GetWorker()
		fmt.Fprintf(stdout, "Worker:    %s (%s)\n", w.GetWorkerId(), w.GetActivityState())
		fmt.Fprintf(stdout, "Principal: %s\n", w.GetPrincipalUri())
		fmt.Fprintf(stdout, "Session:   %s (%s)\n", w.GetSessionId(), w.GetStatus())
		fmt.Fprintf(stdout, "Slots:     %d / %d occupied\n", w.GetOccupiedSlots(), w.GetTotalSlots())
		for _, sl := range resp.GetSlots() {
			fmt.Fprintf(stdout, "  Slot %s: task=%s job=%s attempt=%s\n", sl.GetSlotId(), sl.GetTaskId(), sl.GetJobId(), sl.GetAttemptId())
		}
		return 0
	}

	resp, err := mgmt.ListWorkers(callCtx, &nexusv1.ListWorkersRequest{
		Search:         searchFlag,
		ActivityFilter: activityFlag,
		PageSize:       int32(pageSizeFlag),
		Offset:         int32(offsetFlag),
	})
	if err != nil {
		fmt.Fprintf(stderr, "workers: ListWorkers failed: %v\n", err)
		return 1
	}
	if jsonFlag {
		_ = printProtoJSON(stdout, resp)
		return 0
	}

	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "WORKER_ID\tACTIVITY\tSLOTS\tSESSION_ID\tPRINCIPAL")
	for _, w := range resp.GetWorkers() {
		fmt.Fprintf(tw, "%s\t%s\t%d/%d\t%s\t%s\n",
			w.GetWorkerId(), w.GetActivityState(), w.GetOccupiedSlots(), w.GetTotalSlots(), w.GetSessionId(), w.GetPrincipalId())
	}
	_ = tw.Flush()
	fmt.Fprintf(stdout, "Total: %d\n", resp.GetTotalCount())
	return 0
}

func runClusterCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cluster", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		addrFlag string
		jsonFlag bool
		tlsCfg   security.TLSConfig
	)
	fs.StringVar(&addrFlag, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.BoolVar(&jsonFlag, "json", false, "Emit JSON output")
	registerTLSFlags(fs, &tlsCfg)

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	mgmt, conn, err := dialManagementService(addrFlag, tlsCfg, security.RoleObserver)
	if err != nil {
		fmt.Fprintf(stderr, "cluster: %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
	defer cancel()
	resp, err := mgmt.GetClusterSummary(callCtx, &nexusv1.GetClusterSummaryRequest{})
	if err != nil {
		fmt.Fprintf(stderr, "cluster: RPC failed: %v\n", err)
		return 1
	}
	if jsonFlag {
		_ = printProtoJSON(stdout, resp)
		return 0
	}

	fmt.Fprintf(stdout, "Workers: total=%d active=%d (busy=%d idle=%d) expired=%d unavailable=%d\n",
		resp.GetTotalWorkers(), resp.GetActiveWorkers(), resp.GetBusyWorkers(),
		resp.GetIdleWorkers(), resp.GetExpiredWorkers(), resp.GetUnavailableWorkers())
	fmt.Fprintf(stdout, "Slots:   total=%d occupied=%d available=%d\n",
		resp.GetTotalSlots(), resp.GetOccupiedSlots(), resp.GetAvailableSlots())
	fmt.Fprintf(stdout, "Store:   %s (schema v%d, epoch %d)\n",
		resp.GetStoreBackend(), resp.GetSchemaVersion(), resp.GetAuthorityEpoch())
	return 0
}

func runEventsCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("events", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		addrFlag      string
		clusterFlag   bool
		searchFlag    string
		severityFlag  string
		eventTypeFlag string
		pageSizeFlag  int
		offsetFlag    int
		jsonFlag      bool
		tlsCfg        security.TLSConfig
	)
	fs.StringVar(&addrFlag, "controller", config.DefaultListenAddr, "Controller gRPC address")
	fs.BoolVar(&clusterFlag, "cluster", false, "Query observer cluster-wide activity")
	fs.StringVar(&searchFlag, "search", "", "Search job, task, or worker ID")
	fs.StringVar(&severityFlag, "severity", "", "Filter by severity (info, warning, error)")
	fs.StringVar(&eventTypeFlag, "event-type", "", "Filter by event type")
	fs.IntVar(&pageSizeFlag, "page-size", 20, "Maximum events per page (1..100)")
	fs.IntVar(&offsetFlag, "offset", 0, "Pagination offset")
	fs.BoolVar(&jsonFlag, "json", false, "Emit JSON output")
	registerTLSFlags(fs, &tlsCfg)

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	sev := nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_UNSPECIFIED
	switch strings.ToLower(severityFlag) {
	case "":
	case "info":
		sev = nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_INFO
	case "warning":
		sev = nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_WARNING
	case "error":
		sev = nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_ERROR
	default:
		fmt.Fprintf(stderr, "events: invalid severity %q\n", severityFlag)
		return 2
	}

	callCtx, cancel := context.WithTimeout(ctx, config.DefaultCallTimeout)
	defer cancel()

	var events []*nexusv1.ActivityEvent
	var totalCount int32

	if clusterFlag {
		mgmt, conn, err := dialManagementService(addrFlag, tlsCfg, security.RoleObserver)
		if err != nil {
			fmt.Fprintf(stderr, "events: %v\n", err)
			return 1
		}
		defer func() { _ = conn.Close() }()
		resp, err := mgmt.ListClusterActivity(callCtx, &nexusv1.ListClusterActivityRequest{
			Search:         searchFlag,
			SeverityFilter: sev,
			EventType:      eventTypeFlag,
			PageSize:       int32(pageSizeFlag),
			Offset:         int32(offsetFlag),
		})
		if err != nil {
			fmt.Fprintf(stderr, "events: RPC failed: %v\n", err)
			return 1
		}
		if jsonFlag {
			_ = printProtoJSON(stdout, resp)
			return 0
		}
		events = resp.GetEvents()
		totalCount = resp.GetTotalCount()
	} else {
		if err := validateClientAddrAndTLS(addrFlag, tlsCfg); err != nil {
			fmt.Fprintf(stderr, "events: %v\n", err)
			return 2
		}
		client, conn, err := dialJobService(addrFlag, tlsCfg)
		if err != nil {
			fmt.Fprintf(stderr, "events: %v\n", err)
			return 1
		}
		defer func() { _ = conn.Close() }()
		resp, err := client.ListClientActivity(callCtx, &nexusv1.ListClientActivityRequest{
			Search:         searchFlag,
			SeverityFilter: sev,
			EventType:      eventTypeFlag,
			PageSize:       int32(pageSizeFlag),
			Offset:         int32(offsetFlag),
		})
		if err != nil {
			fmt.Fprintf(stderr, "events: RPC failed: %v\n", err)
			return 1
		}
		if jsonFlag {
			_ = printProtoJSON(stdout, resp)
			return 0
		}
		events = resp.GetEvents()
		totalCount = resp.GetTotalCount()
	}

	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "TIMESTAMP\tSEVERITY\tSOURCE\tTYPE\tSUMMARY")
	for _, ev := range events {
		ts := "-"
		if ev.GetTimestamp() != nil {
			ts = ev.GetTimestamp().AsTime().UTC().Format("2006-01-02T15:04:05Z")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", ts, ev.GetSeverity(), ev.GetSource(), ev.GetEventType(), ev.GetSummary())
	}
	_ = tw.Flush()
	fmt.Fprintf(stdout, "Total: %d\n", totalCount)
	_ = json.Marshal
	return 0
}

func parseCLIJobState(raw string) (nexusv1.JobState, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all":
		return nexusv1.JobState_JOB_STATE_UNSPECIFIED, nil
	case "pending":
		return nexusv1.JobState_JOB_STATE_PENDING, nil
	case "running":
		return nexusv1.JobState_JOB_STATE_RUNNING, nil
	case "completed":
		return nexusv1.JobState_JOB_STATE_COMPLETED, nil
	case "failed":
		return nexusv1.JobState_JOB_STATE_FAILED, nil
	case "cancelled":
		return nexusv1.JobState_JOB_STATE_CANCELLED, nil
	default:
		return nexusv1.JobState_JOB_STATE_UNSPECIFIED, fmt.Errorf("unsupported job state %q", raw)
	}
}
