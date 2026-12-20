// Translated from app/utils/workers.py.

// Package workers runs a worker that polls a database queue until its context is done.
//
// Signal handling is not here. As in the original, the server stops the workers on
// SIGHUP, SIGTERM and SIGINT (ADR 0019 and ADR 0054): it cancels the context of
// RunForever. This replaces the stop event of the original.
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
//
// TODO(port): after parity, refactor the Worker interface. For example, a worker can keep
// its session, in place of a session argument on each method.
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

// TODO(port): after parity, refactor mainLoop and RunForever when the uses of the workers
// are clear. They are functions and not methods, because a Go interface has no method
// bodies.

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

// task is a task of RunForever, by the name that the original logs.
type task string

const (
	untilStopped task = "[until_stopped]"
	mainLoopTask task = "[main_loop]"
)

// loopEnd is what the goroutine of RunForever sends when the loop ends.
type loopEnd struct {
	loopErr  error // The error of mainLoop. It is never nil.
	closeErr error // The error of the close of the session, or nil.
}

// RunForever runs the worker w until ctx is done, or until the loop of the worker fails.
// It calls Startup, then polls the queue in a goroutine. The worker has one session for all
// its life. The goroutine closes the session when the loop ends.
//
// RunForever returns the error of Startup, or the error of the close of the session. It
// logs the error that ended the loop, also the cancellation, and does not return it, like
// the original. When the loop does not stop within 15 s after the cancel, RunForever
// returns nil. The session then stays open until the loop ends, and the goroutine does
// not report the error of the close.
func RunForever[T any](ctx context.Context, w Worker[T]) error {
	session := database.NewSession()
	loopCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	if err := w.Startup(loopCtx, session); err != nil {
		return errors.Join(fmt.Errorf("start the worker: %w", err), session.Close())
	}
	// A channel and not errgroup: the wait at the end has a timeout of 15 s, and
	// errgroup.Wait has none.
	// The goroutine closes the session after the loop, so that only one goroutine uses
	// the session. The buffer lets the goroutine end when RunForever no longer waits.
	loopResult := make(chan loopEnd, 1)
	go func() {
		loopErr := mainLoop(loopCtx, w, session)
		loopResult <- loopEnd{loopErr: loopErr, closeErr: session.Close()}
	}()

	var end loopEnd
	loopEnded := false
	done, pending := untilStopped, mainLoopTask
	select {
	case <-ctx.Done():
	case end = <-loopResult:
		loopEnded = true
		done, pending = mainLoopTask, untilStopped
	}
	slog.InfoContext(ctx, fmt.Sprintf("Waiting for tasks to finish done=%v/pending=%v", done, pending))
	// The original counts every task of the process. Only the pending task of the pair is
	// known here.
	slog.InfoContext(ctx, "Cancelling 1 tasks")
	cancel()

	// The original closes the session before it waits for the cancelled tasks. A
	// *database.Session is not safe for concurrent use, so the goroutine closes it after the
	// loop ends.
	if !loopEnded {
		select {
		case end = <-loopResult:
		case <-time.After(15 * time.Second):
			slog.InfoContext(ctx, "Tasks failed to cancel")
			slog.InfoContext(ctx, "stopping loop")
			return nil
		}
	}
	// The error tells why the loop ended. A cancellation is the normal stop.
	if errors.Is(end.loopErr, context.Canceled) {
		slog.InfoContext(ctx, "main loop ended", "err", end.loopErr)
	} else {
		slog.ErrorContext(ctx, "main loop failed", "err", end.loopErr)
	}

	slog.InfoContext(ctx, "stopping loop")
	if end.closeErr != nil {
		return fmt.Errorf("close the session of the worker: %w", end.closeErr)
	}
	return nil
}

// PORT STATUS: confidence=medium todos=2
