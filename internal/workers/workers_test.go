package workers_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/nevkontakte/microblog.go/internal/database"
	"github.com/nevkontakte/microblog.go/internal/workers"
)

// queueWorker processes the numbers of its queue. When the queue is empty, it calls
// onEmpty. The tests run no statement, so the session needs no database.
type queueWorker struct {
	workers.BaseWorker

	queue      []int
	onEmpty    func()
	failGet    error
	failOn     int // ProcessMessage fails for this number, when it is not 0
	processed  []int
	sessions   map[*database.Session]bool
	getCalls   int
	startupErr error
	started    bool
}

func (w *queueWorker) Startup(ctx context.Context, session *database.Session) error {
	w.started = true
	w.sessions[session] = true
	return w.startupErr
}

func (w *queueWorker) GetNextMessage(ctx context.Context, session *database.Session) (*int, error) {
	w.getCalls++
	w.sessions[session] = true
	if w.failGet != nil {
		return nil, w.failGet
	}
	if len(w.queue) == 0 {
		w.onEmpty()
		return nil, nil
	}
	next := w.queue[0]
	w.queue = w.queue[1:]
	return &next, nil
}

func (w *queueWorker) ProcessMessage(ctx context.Context, session *database.Session, message *int) error {
	w.sessions[session] = true
	if *message == w.failOn {
		return errors.New("process failed")
	}
	w.processed = append(w.processed, *message)
	return nil
}

func newQueueWorker(queue ...int) *queueWorker {
	return &queueWorker{queue: queue, onEmpty: func() {}, sessions: map[*database.Session]bool{}}
}

func TestRunForeverProcessesTheQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newQueueWorker(1, 2)
	w.onEmpty = cancel

	if err := workers.RunForever[int](ctx, w); err != nil {
		t.Fatalf("want: RunForever() returns no error; got: %v", err)
	}
	if diff := cmp.Diff([]int{1, 2}, w.processed); diff != "" {
		t.Errorf("RunForever() processed messages with diff (-want,+got):\n%s", diff)
	}
	if !w.started {
		t.Errorf("want: RunForever() calls Startup; got: no call")
	}
	if len(w.sessions) != 1 {
		t.Errorf("want: RunForever() gives the same session to each call; got: %d sessions", len(w.sessions))
	}
}

func TestRunForeverStopsWhenIdle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newQueueWorker()
	// Cancel while the loop sleeps for 2 s after an empty poll.
	w.onEmpty = func() { time.AfterFunc(100*time.Millisecond, cancel) }

	start := time.Now()
	if err := workers.RunForever[int](ctx, w); err != nil {
		t.Fatalf("want: RunForever() returns no error; got: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("want: RunForever() stops during its sleep, within 1 s; got: %v", elapsed)
	}
	if w.getCalls != 1 {
		t.Errorf("want: RunForever() polls the queue once; got: %d polls", w.getCalls)
	}
}

func TestRunForeverStopsOnError(t *testing.T) {
	tests := []struct {
		name          string
		worker        *queueWorker
		wantProcessed []int
	}{
		{"ProcessMessage fails", &queueWorker{queue: []int{1, 2, 3}, failOn: 2}, []int{1}},
		{"GetNextMessage fails", &queueWorker{queue: []int{1}, failGet: errors.New("query failed")}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := tt.worker
			w.onEmpty = func() { t.Errorf("want: the loop ends at the error; got: a poll of the empty queue") }
			w.sessions = map[*database.Session]bool{}

			// Like the original, RunForever logs the error of the loop and does not return it.
			if err := workers.RunForever[int](context.Background(), w); err != nil {
				t.Fatalf("want: RunForever() returns no error; got: %v", err)
			}
			if diff := cmp.Diff(tt.wantProcessed, w.processed); diff != "" {
				t.Errorf("RunForever() processed messages with diff (-want,+got):\n%s", diff)
			}
		})
	}
}

func TestRunForeverStartupError(t *testing.T) {
	startupErr := errors.New("startup failed")
	w := newQueueWorker(1)
	w.startupErr = startupErr

	err := workers.RunForever[int](context.Background(), w)
	if !errors.Is(err, startupErr) {
		t.Errorf("want: RunForever() returns the error of Startup; got: %v", err)
	}
	if w.getCalls != 0 {
		t.Errorf("want: RunForever() does not poll the queue after Startup fails; got: %d polls", w.getCalls)
	}
}
