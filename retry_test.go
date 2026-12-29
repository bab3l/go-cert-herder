package certherder

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// script answers one request after another from a list, without a network, so
// that synctest can skip the waiting.
type script struct {
	steps  []step
	bodies []string
	times  []time.Time
}

type step struct {
	status int
	body   string
	header string // Retry-After
}

func (s *script) RoundTrip(req *http.Request) (*http.Response, error) {
	body := ""
	if req.Body != nil {
		data, _ := io.ReadAll(req.Body)
		body = string(data)
	}
	s.bodies = append(s.bodies, body)
	s.times = append(s.times, time.Now())
	next := s.steps[min(len(s.bodies), len(s.steps))-1]
	if next.status == 0 {
		return nil, errors.New("connection refused")
	}
	resp := &http.Response{
		StatusCode: next.status,
		Status:     http.StatusText(next.status),
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(next.body)),
		Request:    req,
	}
	if next.header != "" {
		resp.Header.Set("Retry-After", next.header)
	}
	return resp, nil
}

func scripted(t *testing.T, steps ...step) (*Client, *script) {
	t.Helper()
	s := &script{steps: steps}
	c, err := New("http://cert-herder", testKey, WithHTTPClient(&http.Client{Transport: s}))
	if err != nil {
		t.Fatal(err)
	}
	return c, s
}

const busy = `{"error":{"code":"in_progress","message":"still running"}}`

func TestRetries(t *testing.T) {
	consumer := *NewConsumerInput("a", []string{"a"})
	get := func(ctx context.Context, c *Client) error {
		_, _, err := c.ConsumersAPI.GetConsumer(ctx, "x").Execute()
		return err
	}
	post := func(ctx context.Context, c *Client) error {
		_, _, err := c.ConsumersAPI.CreateConsumer(ctx).ConsumerInput(consumer).Execute()
		return err
	}
	keyed := func(ctx context.Context, c *Client) error {
		_, _, err := c.ConsumersAPI.CreateConsumer(ctx).ConsumerInput(consumer).IdempotencyKey(NewIdempotencyKey()).Execute()
		return err
	}
	patch := func(ctx context.Context, c *Client) error {
		_, _, err := c.ConsumersAPI.PatchConsumer(ctx, "x").ConsumerPatch(ConsumerPatch{}).Execute()
		return err
	}
	ok := step{status: 200, body: `{}`}

	for name, test := range map[string]struct {
		call   func(context.Context, *Client) error
		steps  []step
		calls  int
		status int
		waited time.Duration
	}{
		"get":                  {get, []step{{status: 503}, {status: 0}, ok}, 3, 0, 600 * time.Millisecond},
		"gives up":             {get, []step{{status: 502}}, 4, 502, 1400 * time.Millisecond},
		"retry-after":          {get, []step{{status: 429, header: "7"}, ok}, 2, 0, 7 * time.Second},
		"retry-after too long": {get, []step{{status: 429, header: "600"}}, 1, 429, 0},
		"not temporary":        {get, []step{{status: 500}}, 1, 500, 0},
		"post":                 {post, []step{{status: 503}, ok}, 1, 503, 0},
		"patch":                {patch, []step{{status: 503}, ok}, 1, 503, 0},
		"keyed post":           {keyed, []step{{status: 0}, {status: 409, body: busy}, ok}, 3, 0, 600 * time.Millisecond},
		"keyed conflict":       {keyed, []step{{status: 409, body: `{"error":{"code":"exists"}}`}}, 1, 409, 0},
		"unkeyed in progress":  {get, []step{{status: 409, body: busy}}, 1, 409, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, s := scripted(t, test.steps...)
				start := time.Now()
				err := test.call(t.Context(), c)
				if StatusCode(err) != test.status || (test.status == 0 && err != nil) {
					t.Errorf("error %v", err)
				}
				if test.status == 409 && ErrorCode(err) == "" {
					t.Error("the body of the conflict is lost")
				}
				if len(s.bodies) != test.calls || time.Since(start) != test.waited {
					t.Errorf("%d calls in %v", len(s.bodies), time.Since(start))
				}
				for _, body := range s.bodies {
					if body != s.bodies[0] {
						t.Errorf("the body changed: %q", body)
					}
				}
			})
		})
	}
}

func TestRetriesEndWithTheContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := scripted(t, step{status: 503, header: "20"})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, _, err := c.ConsumersAPI.ListConsumers(ctx).Execute()
		if !errors.Is(err, context.DeadlineExceeded) || len(s.bodies) != 1 {
			t.Errorf("%d calls, %v", len(s.bodies), err)
		}
	})
}

func job(state string) step {
	return step{status: 200, body: `{"id":"j","kind":"cert.issue","state":"` + state + `","last_error":"CA said no"}`}
}

func TestWaitForJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, s := scripted(t, job("queued"), job("running"), job("something new"), job("running"), job("running"), job("running"), job("succeeded"))
		start := time.Now()
		done, err := c.WaitForJob(t.Context(), "j")
		if err != nil || done.State != JOBSTATE_SUCCEEDED {
			t.Fatal(done, err)
		}
		// 0.5, 1, 2, 4, 5 and 5 seconds.
		if len(s.times) != 7 || time.Since(start) != 17500*time.Millisecond {
			t.Errorf("%d polls in %v", len(s.times), time.Since(start))
		}
	})
}

func TestWaitForJobFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, _ := scripted(t, job("failed"))
		done, err := c.WaitForJob(t.Context(), "j")
		var failed *JobFailedError
		if !errors.As(err, &failed) || done.State != JOBSTATE_FAILED || !strings.Contains(err.Error(), "CA said no") {
			t.Error(done, err)
		}

		c, _ = scripted(t, step{status: 404, body: `{"error":{"code":"not_found","message":"no such job"}}`})
		if done, err := c.WaitForJob(t.Context(), "j"); done != nil || !IsNotFound(err) {
			t.Error(done, err)
		}

		c, _ = scripted(t, job("running"))
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		done, err = c.WaitForJob(ctx, "j")
		if !errors.Is(err, context.DeadlineExceeded) || done.State != JOBSTATE_RUNNING {
			t.Error(done, err)
		}
	})
}

func TestWaitForJobStopsAtTheFirstFailure(t *testing.T) {
	queued := func(attempts, lastError string) step {
		return step{status: 200, body: `{"id":"j","kind":"cert.issue","state":"queued","attempts":` + attempts +
			`,"last_error":"` + lastError + `"}`}
	}
	synctest.Test(t, func(t *testing.T) {
		// Neither a job that was made to run again nor one that was only put
		// back has failed.
		c, s := scripted(t, queued("0", "old error"), queued("1", ""), job("running"), queued("1", "CA said no"), job("succeeded"))
		got, err := c.WaitForJob(t.Context(), "j", StopAtFirstFailure())
		var failed *JobFailedError
		if !errors.As(err, &failed) || got.State != JOBSTATE_QUEUED || len(s.bodies) != 4 ||
			!strings.Contains(err.Error(), "waits to be retried: CA said no") {
			t.Error(got, err, len(s.bodies))
		}

		// Without the option the wait goes on.
		c, _ = scripted(t, queued("1", "CA said no"), job("succeeded"))
		if got, err := c.WaitForJob(t.Context(), "j"); err != nil || got.State != JOBSTATE_SUCCEEDED {
			t.Error(got, err)
		}
	})
}
