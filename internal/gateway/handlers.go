package gateway

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strconv"
	"strings"
	"time"

	nexusv1 "github.com/ByteCraft0/NexusGrid/api/nexus/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (g *Gateway) rpcContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), g.cfg.RPCTimeout)
}

func (g *Gateway) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (g *Gateway) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if req.Token == "" {
		writeJSONError(w, http.StatusUnauthorized, "bootstrap token required")
		return
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	now := time.Now().UTC()
	if g.bootstrapUsed || now.After(g.bootstrapExp) || subtle.ConstantTimeCompare([]byte(req.Token), g.bootstrapHash) != 1 {
		writeJSONError(w, http.StatusUnauthorized, "invalid, expired, or already-used bootstrap token")
		return
	}
	g.bootstrapUsed = true

	sessID, err := randomHex(32)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	csrfTok, err := randomHex(24)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to create csrf token")
		return
	}

	// Bound active sessions.
	if len(g.sessions) >= maxSessions {
		for k, s := range g.sessions {
			if now.After(s.expiresAt) {
				delete(g.sessions, k)
			}
		}
		if len(g.sessions) >= maxSessions {
			for k := range g.sessions {
				delete(g.sessions, k)
				break
			}
		}
	}

	exp := now.Add(g.cfg.SessionTTL)
	g.sessions[sessID] = sessionRecord{
		id:        sessID,
		csrfToken: csrfTok,
		expiresAt: exp,
	}

	http.SetCookie(w, &http.Cookie{
		Name:     g.cookieName,
		Value:    sessID,
		Path:     "/",
		Expires:  exp,
		MaxAge:   int(g.cfg.SessionTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"csrfToken":     csrfTok,
		"expiresAt":     exp.Format(time.RFC3339),
	})
}

func (g *Gateway) handleSessionStatus(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(g.cookieName)
	if err != nil || cookie.Value == "" {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	g.mu.Lock()
	sess, ok := g.sessions[cookie.Value]
	now := time.Now().UTC()
	if ok && now.After(sess.expiresAt) {
		delete(g.sessions, cookie.Value)
		ok = false
	}
	g.mu.Unlock()

	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"csrfToken":     sess.csrfToken,
		"expiresAt":     sess.expiresAt.Format(time.RFC3339),
	})
}

func (g *Gateway) handleLogout(w http.ResponseWriter, r *http.Request, sess sessionRecord) {
	g.mu.Lock()
	delete(g.sessions, sess.id)
	g.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     g.cookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (g *Gateway) handleControllerInfo(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	ctx, cancel := g.rpcContext(r)
	defer cancel()

	var info *nexusv1.GetControllerInfoResponse
	var err error
	if g.clientMgmt != nil {
		info, err = g.clientMgmt.GetControllerInfo(ctx, &nexusv1.GetControllerInfoRequest{})
	} else if g.observerMgmt != nil {
		info, err = g.observerMgmt.GetControllerInfo(ctx, &nexusv1.GetControllerInfoRequest{})
	} else {
		writeJSONError(w, http.StatusServiceUnavailable, "no controller identity configured")
		return
	}
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}

	scopes := append([]string(nil), info.AuthorizedScopes...)
	if g.clientMgmt != nil && g.observerMgmt != nil && g.clientMgmt != g.observerMgmt {
		// Combined view: check observer identity explicitly without elevating client privileges.
		if obsInfo, obsErr := g.observerMgmt.GetControllerInfo(ctx, &nexusv1.GetControllerInfoRequest{}); obsErr == nil {
			scopes = append(scopes, obsInfo.AuthorizedScopes...)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"available":            info.Available,
		"controllerEndpoint":   g.cfg.ControllerAddr,
		"buildVersion":         info.BuildVersion,
		"protocolVersion":      info.ProtocolVersion,
		"storeBackend":         info.StoreBackend,
		"schemaVersion":        info.SchemaVersion,
		"securityMode":         info.SecurityMode,
		"negotiatedTlsVersion": info.NegotiatedTlsVersion,
		"callerPrincipal":      info.CallerPrincipal,
		"callerRole":           info.CallerRole,
		"callerUri":            info.CallerUri,
		"authorizedScopes":     scopes,
		"hasClientIdentity":    g.jobClient != nil,
		"hasObserverIdentity":  g.observerMgmt != nil,
		"serverTime":           formatTS(info.ServerTime),
		"authorityEpoch":       info.AuthorityEpoch,
		"certNotBefore":        info.CertNotBefore,
		"certNotAfter":         info.CertNotAfter,
	})
}

func (g *Gateway) handleListJobs(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	if g.jobClient == nil {
		writeJSONError(w, http.StatusForbidden, "client identity not configured on gateway")
		return
	}
	q := r.URL.Query()
	offset, err := parseNonNegInt32(q.Get("offset"), 0)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid offset")
		return
	}
	pageSize, err := parseNonNegInt32(q.Get("pageSize"), 20)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid pageSize")
		return
	}
	stateFilter, err := parseJobStateParam(q.Get("state"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid state filter")
		return
	}

	ctx, cancel := g.rpcContext(r)
	defer cancel()

	resp, err := g.jobClient.ListJobs(ctx, &nexusv1.ListJobsRequest{
		Search:      q.Get("search"),
		StateFilter: stateFilter,
		PageSize:    pageSize,
		Offset:      offset,
	})
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}

	jobs := make([]map[string]any, 0, len(resp.Jobs))
	for _, j := range resp.Jobs {
		jobs = append(jobs, serializeJobSummary(j))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"jobs":       jobs,
		"totalCount": resp.TotalCount,
		"nextOffset": resp.NextOffset,
		"hasMore":    resp.HasMore,
		"stateCounts": map[string]any{
			"total":     resp.StateCounts.GetTotal(),
			"pending":   resp.StateCounts.GetPending(),
			"running":   resp.StateCounts.GetRunning(),
			"completed": resp.StateCounts.GetCompleted(),
			"failed":    resp.StateCounts.GetFailed(),
			"cancelled": resp.StateCounts.GetCancelled(),
		},
	})
}

func (g *Gateway) handleSubmitJob(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	if g.jobClient == nil {
		writeJSONError(w, http.StatusForbidden, "client identity not configured on gateway")
		return
	}
	var req struct {
		RequestID  string `json:"requestId"`
		Workload   string `json:"workload"`
		RangeStart int64  `json:"rangeStart"`
		RangeEnd   int64  `json:"rangeEnd"`
		ChunkSize  int64  `json:"chunkSize"`
	}
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	ctx, cancel := g.rpcContext(r)
	defer cancel()

	resp, err := g.jobClient.SubmitJob(ctx, &nexusv1.SubmitJobRequest{
		RequestId: req.RequestID,
		Workload:  req.Workload,
		ChunkSize: req.ChunkSize,
		Params: &nexusv1.SubmitJobRequest_CountPrimes{
			CountPrimes: &nexusv1.CountPrimesParams{
				RangeStart: req.RangeStart,
				RangeEnd:   req.RangeEnd,
			},
		},
	})
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"jobId":        resp.JobId,
		"state":        jobStateString(resp.State),
		"createdAt":    formatTS(resp.CreatedAt),
		"deduplicated": resp.Deduplicated,
	})
}

func (g *Gateway) handleGetJob(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	if g.jobClient == nil {
		writeJSONError(w, http.StatusForbidden, "client identity not configured on gateway")
		return
	}
	jobID := r.PathValue("id")
	if jobID == "" {
		writeJSONError(w, http.StatusBadRequest, "job id is required")
		return
	}
	q := r.URL.Query()
	taskOffset, err := parseNonNegInt32(q.Get("taskOffset"), 0)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid taskOffset")
		return
	}
	maxTasks, err := parseNonNegInt32(q.Get("maxTasks"), 100)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid maxTasks")
		return
	}

	ctx, cancel := g.rpcContext(r)
	defer cancel()

	resp, err := g.jobClient.GetJob(ctx, &nexusv1.GetJobRequest{
		JobId:      jobID,
		TaskOffset: taskOffset,
		MaxTasks:   maxTasks,
	})
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}

	writeJSON(w, http.StatusOK, serializeGetJobResponse(resp))
}

func (g *Gateway) handleCancelJob(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	if g.jobClient == nil {
		writeJSONError(w, http.StatusForbidden, "client identity not configured on gateway")
		return
	}
	jobID := r.PathValue("id")
	if jobID == "" {
		writeJSONError(w, http.StatusBadRequest, "job id is required")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength > 0 {
		if err := decodeStrictJSON(w, r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}

	ctx, cancel := g.rpcContext(r)
	defer cancel()

	resp, err := g.jobClient.CancelJob(ctx, &nexusv1.CancelJobRequest{
		JobId:  jobID,
		Reason: req.Reason,
	})
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"jobId":       resp.JobId,
		"state":       jobStateString(resp.State),
		"cancelledAt": formatTS(resp.CancelledAt),
	})
}

func (g *Gateway) handleClientActivity(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	if g.jobClient == nil {
		writeJSONError(w, http.StatusForbidden, "client identity not configured on gateway")
		return
	}
	req, err := parseActivityQuery(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := g.rpcContext(r)
	defer cancel()

	resp, err := g.jobClient.ListClientActivity(ctx, &nexusv1.ListClientActivityRequest{
		Search:         req.search,
		SeverityFilter: req.severity,
		EventType:      req.eventType,
		Since:          req.since,
		PageSize:       req.pageSize,
		Offset:         req.offset,
	})
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events":     serializeActivityEvents(resp.Events),
		"totalCount": resp.TotalCount,
		"nextOffset": resp.NextOffset,
		"hasMore":    resp.HasMore,
	})
}

func (g *Gateway) handleClusterSummary(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	if g.observerMgmt == nil {
		writeJSONError(w, http.StatusForbidden, "observer identity not configured on gateway")
		return
	}
	ctx, cancel := g.rpcContext(r)
	defer cancel()

	resp, err := g.observerMgmt.GetClusterSummary(ctx, &nexusv1.GetClusterSummaryRequest{})
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"totalWorkers":       resp.TotalWorkers,
		"activeWorkers":      resp.ActiveWorkers,
		"idleWorkers":        resp.IdleWorkers,
		"busyWorkers":        resp.BusyWorkers,
		"expiredWorkers":     resp.ExpiredWorkers,
		"unavailableWorkers": resp.UnavailableWorkers,
		"totalSlots":         resp.TotalSlots,
		"occupiedSlots":      resp.OccupiedSlots,
		"availableSlots":     resp.AvailableSlots,
		"storeBackend":       resp.StoreBackend,
		"schemaVersion":      resp.SchemaVersion,
		"authorityEpoch":     resp.AuthorityEpoch,
		"serverTime":         formatTS(resp.ServerTime),
	})
}

func (g *Gateway) handleListWorkers(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	if g.observerMgmt == nil {
		writeJSONError(w, http.StatusForbidden, "observer identity not configured on gateway")
		return
	}
	q := r.URL.Query()
	offset, err := parseNonNegInt32(q.Get("offset"), 0)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid offset")
		return
	}
	pageSize, err := parseNonNegInt32(q.Get("pageSize"), 50)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid pageSize")
		return
	}
	ctx, cancel := g.rpcContext(r)
	defer cancel()

	resp, err := g.observerMgmt.ListWorkers(ctx, &nexusv1.ListWorkersRequest{
		Search:         q.Get("search"),
		ActivityFilter: q.Get("activity"),
		PageSize:       pageSize,
		Offset:         offset,
	})
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}
	workers := make([]map[string]any, 0, len(resp.Workers))
	for _, wk := range resp.Workers {
		workers = append(workers, serializeWorkerSummary(wk))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workers":    workers,
		"totalCount": resp.TotalCount,
		"nextOffset": resp.NextOffset,
		"hasMore":    resp.HasMore,
	})
}

func (g *Gateway) handleGetWorker(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	if g.observerMgmt == nil {
		writeJSONError(w, http.StatusForbidden, "observer identity not configured on gateway")
		return
	}
	workerID := r.PathValue("id")
	if workerID == "" {
		writeJSONError(w, http.StatusBadRequest, "worker id is required")
		return
	}
	ctx, cancel := g.rpcContext(r)
	defer cancel()

	resp, err := g.observerMgmt.GetWorker(ctx, &nexusv1.GetWorkerRequest{
		WorkerId:    workerID,
		PrincipalId: r.URL.Query().Get("principalId"),
	})
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}
	slots := make([]map[string]any, 0, len(resp.Slots))
	for _, sl := range resp.Slots {
		slots = append(slots, map[string]any{
			"slotId":         sl.SlotId,
			"taskId":         sl.TaskId,
			"jobId":          sl.JobId,
			"attemptId":      sl.AttemptId,
			"leaseExpiresAt": formatTS(sl.LeaseExpiresAt),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"worker": serializeWorkerSummary(resp.Worker),
		"slots":  slots,
	})
}

func (g *Gateway) handleClusterActivity(w http.ResponseWriter, r *http.Request, _ sessionRecord) {
	if g.observerMgmt == nil {
		writeJSONError(w, http.StatusForbidden, "observer identity not configured on gateway")
		return
	}
	req, err := parseActivityQuery(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := g.rpcContext(r)
	defer cancel()

	resp, err := g.observerMgmt.ListClusterActivity(ctx, &nexusv1.ListClusterActivityRequest{
		Search:         req.search,
		SeverityFilter: req.severity,
		EventType:      req.eventType,
		Since:          req.since,
		PageSize:       req.pageSize,
		Offset:         req.offset,
	})
	if err != nil {
		mapGRPCErrorToHTTP(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events":     serializeActivityEvents(resp.Events),
		"totalCount": resp.TotalCount,
		"nextOffset": resp.NextOffset,
		"hasMore":    resp.HasMore,
	})
}

type activityQuery struct {
	search    string
	severity  nexusv1.ActivitySeverity
	eventType string
	since     *timestamppb.Timestamp
	pageSize  int32
	offset    int32
}

func parseActivityQuery(r *http.Request) (activityQuery, error) {
	q := r.URL.Query()
	offset, err := parseNonNegInt32(q.Get("offset"), 0)
	if err != nil {
		return activityQuery{}, err
	}
	pageSize, err := parseNonNegInt32(q.Get("pageSize"), 20)
	if err != nil {
		return activityQuery{}, err
	}
	sev := nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_UNSPECIFIED
	switch strings.ToLower(q.Get("severity")) {
	case "", "all":
	case "info":
		sev = nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_INFO
	case "warning":
		sev = nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_WARNING
	case "error":
		sev = nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_ERROR
	default:
		return activityQuery{}, strconv.ErrSyntax
	}
	var sinceTS *timestamppb.Timestamp
	if raw := q.Get("since"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return activityQuery{}, err
		}
		sinceTS = timestamppb.New(t)
	}
	return activityQuery{
		search:    q.Get("search"),
		severity:  sev,
		eventType: q.Get("eventType"),
		since:     sinceTS,
		pageSize:  pageSize,
		offset:    offset,
	}, nil
}

func parseNonNegInt32(raw string, def int32) (int32, error) {
	if raw == "" {
		return def, nil
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || v < 0 {
		return 0, strconv.ErrRange
	}
	return int32(v), nil
}

func parseJobStateParam(raw string) (nexusv1.JobState, error) {
	switch strings.ToLower(raw) {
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
		return nexusv1.JobState_JOB_STATE_UNSPECIFIED, strconv.ErrSyntax
	}
}

func jobStateString(s nexusv1.JobState) string {
	switch s {
	case nexusv1.JobState_JOB_STATE_PENDING:
		return "pending"
	case nexusv1.JobState_JOB_STATE_RUNNING:
		return "running"
	case nexusv1.JobState_JOB_STATE_COMPLETED:
		return "completed"
	case nexusv1.JobState_JOB_STATE_FAILED:
		return "failed"
	case nexusv1.JobState_JOB_STATE_CANCELLED:
		return "cancelled"
	default:
		return "unspecified"
	}
}

func taskStateString(s nexusv1.TaskState) string {
	switch s {
	case nexusv1.TaskState_TASK_STATE_PENDING:
		return "pending"
	case nexusv1.TaskState_TASK_STATE_LEASED:
		return "leased"
	case nexusv1.TaskState_TASK_STATE_COMPLETED:
		return "completed"
	case nexusv1.TaskState_TASK_STATE_FAILED:
		return "failed"
	case nexusv1.TaskState_TASK_STATE_CANCELLED:
		return "cancelled"
	default:
		return "unspecified"
	}
}

func attemptStateString(s nexusv1.AttemptState) string {
	switch s {
	case nexusv1.AttemptState_ATTEMPT_STATE_ACTIVE:
		return "active"
	case nexusv1.AttemptState_ATTEMPT_STATE_COMPLETED:
		return "completed"
	case nexusv1.AttemptState_ATTEMPT_STATE_FAILED:
		return "failed"
	case nexusv1.AttemptState_ATTEMPT_STATE_EXPIRED:
		return "expired"
	case nexusv1.AttemptState_ATTEMPT_STATE_REVOKED:
		return "revoked"
	default:
		return "unspecified"
	}
}

func formatTS(ts *timestamppb.Timestamp) any {
	if ts == nil || !ts.IsValid() {
		return nil
	}
	return ts.AsTime().UTC().Format(time.RFC3339)
}

func serializeJobSummary(j *nexusv1.JobSummary) map[string]any {
	m := map[string]any{
		"jobId":       j.JobId,
		"requestId":   j.RequestId,
		"workload":    j.Workload,
		"state":       jobStateString(j.State),
		"chunkSize":   j.ChunkSize,
		"createdAt":   formatTS(j.CreatedAt),
		"updatedAt":   formatTS(j.UpdatedAt),
		"completedAt": formatTS(j.CompletedAt),
		"progress": map[string]any{
			"totalTasks":     j.Progress.GetTotalTasks(),
			"pendingTasks":   j.Progress.GetPendingTasks(),
			"leasedTasks":    j.Progress.GetLeasedTasks(),
			"completedTasks": j.Progress.GetCompletedTasks(),
			"failedTasks":    j.Progress.GetFailedTasks(),
			"cancelledTasks": j.Progress.GetCancelledTasks(),
			"retryingTasks":  j.Progress.GetRetryingTasks(),
			"totalAttempts":  j.Progress.GetTotalAttempts(),
		},
	}
	if j.CountPrimesParams != nil {
		m["rangeStart"] = j.CountPrimesParams.RangeStart
		m["rangeEnd"] = j.CountPrimesParams.RangeEnd
	}
	if res := j.GetResult(); res != nil && res.GetCountPrimes() != nil {
		m["primeCount"] = res.GetCountPrimes().PrimeCount
	}
	if fail := j.GetFailure(); fail != nil {
		m["failure"] = map[string]any{
			"code":    fail.Code.String(),
			"message": fail.Message,
		}
	}
	return m
}

func serializeGetJobResponse(resp *nexusv1.GetJobResponse) map[string]any {
	tasks := make([]map[string]any, 0, len(resp.Tasks))
	for _, t := range resp.Tasks {
		atts := make([]map[string]any, 0, len(t.Attempts))
		for _, a := range t.Attempts {
			am := map[string]any{
				"attemptId":      a.AttemptId,
				"attemptNumber":  a.AttemptNumber,
				"workerId":       a.WorkerId,
				"sessionId":      a.SessionId,
				"slotId":         a.SlotId,
				"principalId":    a.PrincipalId,
				"state":          attemptStateString(a.State),
				"createdAt":      formatTS(a.CreatedAt),
				"updatedAt":      formatTS(a.UpdatedAt),
				"completedAt":    formatTS(a.CompletedAt),
				"leaseExpiresAt": formatTS(a.LeaseExpiresAt),
				"hardDeadline":   formatTS(a.HardDeadline),
			}
			if a.Result != nil && a.Result.GetCountPrimes() != nil {
				am["primeCount"] = a.Result.GetCountPrimes().PrimeCount
			}
			if a.Failure != nil {
				am["failure"] = map[string]any{
					"code":      a.Failure.Code.String(),
					"message":   a.Failure.Message,
					"retryable": a.Failure.Retryable,
				}
			}
			atts = append(atts, am)
		}
		tm := map[string]any{
			"taskId":           t.TaskId,
			"state":            taskStateString(t.State),
			"attemptCount":     t.AttemptCount,
			"currentAttemptId": t.CurrentAttemptId,
			"workerId":         t.WorkerId,
			"sessionId":        t.SessionId,
			"retryReadyAt":     formatTS(t.RetryReadyAt),
			"createdAt":        formatTS(t.CreatedAt),
			"completedAt":      formatTS(t.CompletedAt),
			"attempts":         atts,
		}
		if t.CountPrimesParams != nil {
			tm["rangeStart"] = t.CountPrimesParams.RangeStart
			tm["rangeEnd"] = t.CountPrimesParams.RangeEnd
		}
		if t.CountPrimesResult != nil {
			tm["primeCount"] = t.CountPrimesResult.PrimeCount
		}
		if t.LastFailure != nil {
			tm["lastFailure"] = map[string]any{
				"code":      t.LastFailure.Code.String(),
				"message":   t.LastFailure.Message,
				"retryable": t.LastFailure.Retryable,
			}
		}
		tasks = append(tasks, tm)
	}

	m := map[string]any{
		"jobId":          resp.JobId,
		"requestId":      resp.RequestId,
		"workload":       resp.Workload,
		"ownerId":        resp.OwnerId,
		"chunkSize":      resp.ChunkSize,
		"state":          jobStateString(resp.State),
		"createdAt":      formatTS(resp.CreatedAt),
		"updatedAt":      formatTS(resp.UpdatedAt),
		"completedAt":    formatTS(resp.CompletedAt),
		"tasksTruncated": resp.TasksTruncated,
		"nextTaskOffset": resp.NextTaskOffset,
		"tasks":          tasks,
		"progress": map[string]any{
			"totalTasks":     resp.Progress.GetTotalTasks(),
			"pendingTasks":   resp.Progress.GetPendingTasks(),
			"leasedTasks":    resp.Progress.GetLeasedTasks(),
			"completedTasks": resp.Progress.GetCompletedTasks(),
			"failedTasks":    resp.Progress.GetFailedTasks(),
			"cancelledTasks": resp.Progress.GetCancelledTasks(),
			"retryingTasks":  resp.Progress.GetRetryingTasks(),
			"totalAttempts":  resp.Progress.GetTotalAttempts(),
		},
	}
	if resp.CountPrimesParams != nil {
		m["rangeStart"] = resp.CountPrimesParams.RangeStart
		m["rangeEnd"] = resp.CountPrimesParams.RangeEnd
	}
	if res := resp.GetResult(); res != nil && res.GetCountPrimes() != nil {
		m["primeCount"] = res.GetCountPrimes().PrimeCount
	}
	if fail := resp.GetFailure(); fail != nil {
		m["failure"] = map[string]any{
			"code":    fail.Code.String(),
			"message": fail.Message,
		}
	}
	return m
}

func serializeWorkerSummary(w *nexusv1.WorkerSummary) map[string]any {
	if w == nil {
		return nil
	}
	statusStr := "unspecified"
	switch w.Status {
	case nexusv1.SessionStatus_SESSION_STATUS_ACTIVE:
		statusStr = "active"
	case nexusv1.SessionStatus_SESSION_STATUS_INACTIVE:
		statusStr = "inactive"
	case nexusv1.SessionStatus_SESSION_STATUS_REVOKED:
		statusStr = "revoked"
	}
	workloads := w.SupportedWorkloads
	if workloads == nil {
		workloads = []string{}
	}
	activeJobs := w.ActiveJobIds
	if activeJobs == nil {
		activeJobs = []string{}
	}
	return map[string]any{
		"workerId":           w.WorkerId,
		"principalId":        w.PrincipalId,
		"principalUri":       w.PrincipalUri,
		"sessionId":          w.SessionId,
		"status":             statusStr,
		"activityState":      w.ActivityState,
		"totalSlots":         w.TotalSlots,
		"occupiedSlots":      w.OccupiedSlots,
		"availableSlots":     w.AvailableSlots,
		"supportedWorkloads": workloads,
		"registeredAt":       formatTS(w.RegisteredAt),
		"lastHeartbeatAt":    formatTS(w.LastHeartbeatAt),
		"activeJobIds":       activeJobs,
	}
}

func serializeActivityEvents(events []*nexusv1.ActivityEvent) []map[string]any {
	out := make([]map[string]any, 0, len(events))
	for _, ev := range events {
		sev := "info"
		switch ev.Severity {
		case nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_WARNING:
			sev = "warning"
		case nexusv1.ActivitySeverity_ACTIVITY_SEVERITY_ERROR:
			sev = "error"
		}
		src := "authoritative"
		if ev.Source == nexusv1.ActivitySource_ACTIVITY_SOURCE_DERIVED {
			src = "derived"
		}
		out = append(out, map[string]any{
			"eventId":   ev.EventId,
			"eventType": ev.EventType,
			"severity":  sev,
			"source":    src,
			"timestamp": formatTS(ev.Timestamp),
			"jobId":     ev.JobId,
			"taskId":    ev.TaskId,
			"attemptId": ev.AttemptId,
			"workerId":  ev.WorkerId,
			"sessionId": ev.SessionId,
			"summary":   ev.Summary,
			"detail":    ev.Detail,
		})
	}
	return out
}
