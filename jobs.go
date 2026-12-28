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

// JobFailedError says that a job gave up.
type JobFailedError struct {
	Job Job
}

func (e *JobFailedError) Error() string {
	return fmt.Sprintf("certherder: job %s (%s) failed: %s", e.Job.Id, e.Job.Kind, e.Job.GetLastError())
}

// WaitForJob polls a job until it succeeded or failed, or ctx ends, so give ctx
// a deadline. A job that waits to be retried is not finished. A failed job is
// returned together with a *[JobFailedError]. If ctx ends, the job as last seen
// is returned with the context's error.
func (c *Client) WaitForJob(ctx context.Context, id string) (*Job, error) {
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
