package certherder

import (
	"context"
	"fmt"
	"time"
)

const (
	firstPoll = 500 * time.Millisecond
	maxPoll   = 5 * time.Second
)

// JobFailedError says that a job gave up, or with [StopAtFirstFailure] that an
// attempt failed: then Job.State is queued and the server will try again.
type JobFailedError struct {
	Job Job
}

func (e *JobFailedError) Error() string {
	what := "failed"
	if e.Job.State == JOBSTATE_QUEUED {
		what = "failed and waits to be retried"
	}
	return fmt.Sprintf("certherder: job %s (%s) %s: %s", e.Job.Id, e.Job.Kind, what, e.Job.GetLastError())
}

// WaitOption changes what [Client.WaitForJob] waits for.
type WaitOption func(*waitOptions)

type waitOptions struct {
	firstFailure bool
}

// StopAtFirstFailure ends the wait with a *[JobFailedError] when an attempt has
// failed, instead of waiting through the server's retries.
func StopAtFirstFailure() WaitOption {
	return func(o *waitOptions) { o.firstFailure = true }
}

// WaitForJob polls a job until it succeeded or failed, or ctx ends, so give ctx
// a deadline. A job that waits to be retried is not finished, unless
// [StopAtFirstFailure] is given. A failed job is
// returned together with a *[JobFailedError]. If ctx ends, the job as last seen
// is returned with the context's error.
func (c *Client) WaitForJob(ctx context.Context, id string, opts ...WaitOption) (*Job, error) {
	var o waitOptions
	for _, opt := range opts {
		opt(&o)
	}
	var last *Job
	wait := firstPoll
	for {
		job, _, err := c.JobsAPI.GetJob(ctx, id).Execute()
		if ctx.Err() != nil {
			return last, ctx.Err()
		}
		if err != nil {
			return last, err
		}
		last = job
		switch job.State {
		case JOBSTATE_SUCCEEDED:
			return job, nil
		case JOBSTATE_FAILED:
			return job, &JobFailedError{Job: *job}
		case JOBSTATE_QUEUED:
			// The server sets attempts to 0 when a new request makes a waiting
			// job run now, and keeps its last error.
			if o.firstFailure && job.Attempts > 0 && job.GetLastError() != "" {
				return job, &JobFailedError{Job: *job}
			}
		}

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return last, ctx.Err()
		case <-timer.C:
		}
		wait = min(2*wait, maxPoll)
	}
}
