// Translated from app/utils/workers.py.

// Package workers runs a worker that polls a database queue until its context is done.
//
// Signal handling (SIGHUP, SIGTERM and SIGINT) is not here. ADR 0019 says that the server
// handles SIGTERM and SIGINT and stops the workers. The server cancels the context of
// RunForever. This replaces the stop event of the original.
//
// TODO(port): the original also stops the worker on SIGHUP. ADR 0019 does not name SIGHUP.
// Does the server cancel the context on SIGHUP too?
package workers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nevkontakte/microblog.go/internal/database"
)

// Worker processes the messages of one queue. T is the row struct of the queue.
// RunForever gives the same session to each method.
type Worker[T any] interface {
	// ProcessMessage processes one message of the queue. An error stops the worker.
	ProcessMessage(ctx context.Context, session *database.Session, message *T) error
	// GetNextMessage returns the next message of the queue. It returns nil, nil when the
	// queue has no message. An error stops the worker.
	GetNextMessage(ctx context.Context, session *database.Session) (*T, error)
	// Startup runs once, before the first message. An error stops the worker before it
	// polls the queue.
	Startup(ctx context.Context, session *database.Session) error
}

// BaseWorker gives the default Startup. A worker embeds it.
type BaseWorker struct{}

// Startup does nothing and returns nil.
func (BaseWorker) Startup(ctx context.Context, session *database.Session) error {
	return nil
}

// mainLoop polls the queue until ctx is done. It sleeps 0.5 s after a message and 2 s
// when the queue is empty. It returns the first error of the worker, or the error of ctx.
func mainLoop[T any](ctx context.Context, w Worker[T], session *database.Session) error {
	for ctx.Err() == nil {
		nextMessage, err := w.GetNextMessage(ctx, session)
		if err != nil {
			return fmt.Errorf("get next message: %w", err)
		}
		sleep := 2 * time.Second
		if nextMessage != nil {
			if err := w.ProcessMessage(ctx, session, nextMessage); err != nil {
				return fmt.Errorf("process message: %w", err)
			}
			sleep = 500 * time.Millisecond
		}
		select {
		case <-ctx.Done():
		case <-time.After(sleep):
		}
	}
	return ctx.Err()
}

// RunForever runs the worker w until ctx is done, or until the loop of the worker fails.
// It calls Startup, then polls the queue in a goroutine. The worker has one session for all
// its life.
//
// RunForever returns the error of Startup, or the error of the close of the session. Like
// the original, it logs an error of the loop and does not return it. When the loop does
// not stop within 15 s after the cancel, RunForever returns nil and does not close the
// session.
func RunForever[T any](ctx context.Context, w Worker[T]) error {
	session := database.NewSession()
	loopCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	if err := w.Startup(loopCtx, session); err != nil {
		return errors.Join(fmt.Errorf("start the worker: %w", err), session.Close())
	}
	// A channel and not errgroup: the wait at the end has a timeout of 15 s, and
	// errgroup.Wait has none.
	loopResult := make(chan error, 1)
	go func() { loopResult <- mainLoop(loopCtx, w, session) }()

	var loopErr error
	loopEnded := false
	done, pending := "[until_stopped]", "[main_loop]"
	select {
	case <-ctx.Done():
	case loopErr = <-loopResult:
		loopEnded = true
		done, pending = "[main_loop]", "[until_stopped]"
	}
	slog.InfoContext(ctx, fmt.Sprintf("Waiting for tasks to finish done=%v/pending=%v", done, pending))
	// The original counts every task of the process. Only the pending task of the pair is
	// known here.
	slog.InfoContext(ctx, "Cancelling 1 tasks")
	cancel()

	// TODO(port): the original closes the session before it waits for the cancelled tasks.
	// A *database.Session is not safe for concurrent use, so the port waits first, and
	// closes the session only when the loop has ended. When the loop does not end within 15 s,
	// the port never closes the session (a leak), where the original always does.
	if !loopEnded {
		select {
		case loopErr = <-loopResult:
		case <-time.After(15 * time.Second):
			slog.InfoContext(ctx, "Tasks failed to cancel")
			slog.InfoContext(ctx, "stopping loop")
			return nil
		}
	}
	if loopErr != nil && !errors.Is(loopErr, context.Canceled) {
		slog.ErrorContext(ctx, "main loop failed", "err", loopErr)
	}

	slog.InfoContext(ctx, "stopping loop")
	if err := session.Close(); err != nil {
		return fmt.Errorf("close the session of the worker: %w", err)
	}
	return nil
}

// PORT STATUS: confidence=medium todos=2
