package jobs

import "context"

// RunJob and FailEarly expose the worker internals so external tests can
// drive the cancel/shutdown windows deterministically.
func (o *Orchestrator) RunJob(jobID string) { o.runJob(jobID) }

func (o *Orchestrator) FailEarly(ctx context.Context, jobID string, cause error) {
	o.failEarly(ctx, jobID, cause)
}

// Concurrency returns the current transcode cap.
func (c *Compute) Concurrency() int { return int(c.limit.Load()) }
