// Package connector carries requests to TallyPrime in web mode (plan 2.1): the cloud server
// cannot reach Tally on the office PC, so a small Windows service there (cmd/tally-connector)
// asks the server for its firm's requests over HTTPS, sends them to TallyPrime, and returns the
// answers. On the server, Relay is the HTTP transport of the Tally client: pulls and pushes go
// through it unchanged. Requests and answers are never logged; they hold client data.
//
// [ASSUMPTION] One server process: waiting requests are kept in memory.
package connector

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

// ErrNotConnected is returned when no connector of the firm took the request in time.
var ErrNotConnected = fmt.Errorf("%w: the firm's Tally connector is not connected; start it on the PC with TallyPrime", tally.ErrUnreachable)

// ErrNoSuchRequest is returned for an answer to a request that is not waiting.
var ErrNoSuchRequest = errors.New("connector: no such request is waiting")

// Request is a request to Tally waiting for the firm's connector.
type Request struct {
	ID   string `json:"id"`
	Body string `json:"request"`
}

// Answer is the connector's answer: Tally's reply, or why Tally was not reached.
type Answer struct {
	Status int    `json:"status"` // Tally's HTTP status; 0 when Tally was not reached
	Reply  string `json:"reply"`
	Error  string `json:"error"`
}

type job struct {
	Request
	firm   int64
	taken  bool
	answer chan Answer
}

// Relay holds each firm's requests until its connector takes them and answers.
type Relay struct {
	pickup time.Duration // how long a request waits to be taken
	mu     sync.Mutex
	queue  map[int64][]*job
	wake   map[int64]chan struct{}
	byID   map[string]*job
}

// NewRelay returns a relay whose requests fail if no connector takes them within pickup.
func NewRelay(pickup time.Duration) *Relay {
	return &Relay{pickup: pickup, queue: map[int64][]*job{}, wake: map[int64]chan struct{}{}, byID: map[string]*job{}}
}

func (r *Relay) wakeChan(firm int64) chan struct{} {
	c, ok := r.wake[firm]
	if !ok {
		c = make(chan struct{}, 1)
		r.wake[firm] = c
	}
	return c
}

// RoundTrip sends a request to Tally through the firm's connector; the firm is in the request's
// context (tally.WithFirm).
func (r *Relay) RoundTrip(req *http.Request) (*http.Response, error) {
	firm, ok := tally.FirmFrom(req.Context())
	if !ok {
		return nil, errors.New("connector: a request to Tally without its firm")
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	_ = req.Body.Close()
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	j := &job{Request: Request{ID: hex.EncodeToString(id), Body: string(body)}, firm: firm, answer: make(chan Answer, 1)}
	r.mu.Lock()
	r.queue[firm] = append(r.queue[firm], j)
	r.byID[j.ID] = j
	select {
	case r.wakeChan(firm) <- struct{}{}:
	default:
	}
	r.mu.Unlock()

	timer := time.NewTimer(r.pickup)
	defer timer.Stop()
	for {
		select {
		case a := <-j.answer:
			if a.Status == 0 {
				return nil, fmt.Errorf("%w: %s", tally.ErrUnreachable, a.Error)
			}
			return &http.Response{StatusCode: a.Status, Status: http.StatusText(a.Status), Body: io.NopCloser(bytes.NewReader([]byte(a.Reply))),
				Header: http.Header{"Content-Type": {"text/xml"}}, Request: req, ContentLength: int64(len(a.Reply))}, nil
		case <-req.Context().Done():
			r.drop(j)
			return nil, req.Context().Err()
		case <-timer.C:
			r.mu.Lock()
			taken := j.taken
			r.mu.Unlock()
			if !taken {
				// Never taken: drop it, so a connector that starts later cannot send a stale push.
				r.drop(j)
				return nil, ErrNotConnected
			}
			// Taken: Tally is working on it; wait for the answer or the caller's deadline.
		}
	}
}

func (r *Relay) drop(j *job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.byID, j.ID)
	q := r.queue[j.firm]
	for i, x := range q {
		if x == j {
			r.queue[j.firm] = append(q[:i:i], q[i+1:]...)
			break
		}
	}
}

// Next waits up to wait for the firm's next request and marks it taken. ok is false when none came.
func (r *Relay) Next(ctx context.Context, firm int64, wait time.Duration) (Request, bool) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		r.mu.Lock()
		if q := r.queue[firm]; len(q) > 0 {
			j := q[0]
			r.queue[firm] = q[1:]
			j.taken = true
			r.mu.Unlock()
			return j.Request, true
		}
		wake := r.wakeChan(firm)
		r.mu.Unlock()
		select {
		case <-wake:
		case <-timer.C:
			return Request{}, false
		case <-ctx.Done():
			return Request{}, false
		}
	}
}

// Answer passes the connector's answer to the request waiting for it.
func (r *Relay) Answer(firm int64, id string, a Answer) error {
	r.mu.Lock()
	j, ok := r.byID[id]
	if ok && j.firm == firm && j.taken {
		delete(r.byID, id)
	}
	r.mu.Unlock()
	if !ok || j.firm != firm || !j.taken {
		return ErrNoSuchRequest
	}
	j.answer <- a
	return nil
}
