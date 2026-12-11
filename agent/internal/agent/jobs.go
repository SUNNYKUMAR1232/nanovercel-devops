package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// Job represents a remote operation claimed from /api/machines/jobs/claim.
type Job struct {
	ID      string         `json:"id"`
	Action  string         `json:"action"`
	Target  string         `json:"target"`
	Payload map[string]any `json:"payload,omitempty"`
}

// JobClient polls for jobs and reports results to the control plane.
type JobClient struct {
	controlPlane string
	token        string
	interval     time.Duration
	httpCli      *http.Client
	handler      func(ctx context.Context, job Job) (string, error)
}

// NewJobClient creates a new JobClient.
func NewJobClient(controlPlane, token string, interval time.Duration, handler func(ctx context.Context, job Job) (string, error)) *JobClient {
	return &JobClient{
		controlPlane: strings.TrimRight(controlPlane, "/"),
		token:        token,
		interval:     interval,
		httpCli:      &http.Client{Timeout: 20 * time.Second},
		handler:      handler,
	}
}

// Run starts the job claim/report loop until ctx is cancelled.
func (c *JobClient) Run(ctx context.Context) {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.pollOnce(ctx)
		}
	}
}

func (c *JobClient) pollOnce(ctx context.Context) {
	body, _ := json.Marshal(map[string]any{"token": c.token})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.controlPlane+"/api/machines/jobs/claim", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return
	}
	var claimResp struct {
		Job *Job `json:"job"`
	}
	if err := json.Unmarshal(raw, &claimResp); err != nil || claimResp.Job == nil || claimResp.Job.ID == "" {
		return
	}

	job := *claimResp.Job
	log.Printf("claimed job %s (%s -> %s)", job.ID, job.Action, job.Target)
	output, execErr := c.handler(ctx, job)
	status := "succeeded"
	errMsg := ""
	if execErr != nil {
		status = "failed"
		errMsg = execErr.Error()
	}
	c.reportResult(ctx, job.ID, status, output, errMsg)
}

func (c *JobClient) reportResult(ctx context.Context, jobID, status, output, errMsg string) {
	if len(output) > 16384 {
		output = output[len(output)-16384:]
	}
	payload, _ := json.Marshal(map[string]any{
		"token":  c.token,
		"jobId":  jobID,
		"status": status,
		"output": output,
		"error":  errMsg,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.controlPlane+"/api/machines/jobs/report", bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpCli.Do(req)
	if err != nil {
		log.Printf("job report error (%s): %v", jobID, err)
		return
	}
	resp.Body.Close()
}
